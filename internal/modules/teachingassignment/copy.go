package teachingassignment

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// Copy menyalin tugas mengajar (dan tugas tambahan bila include_duties) dari semester asal ke
// semester kerja. Satu tahun pelajaran: kelas sama; lintas tahun: kelas dipetakan berdasarkan nama.
// Butir yang bentrok (sudah ada, guru utama ganda, guru/mapel nonaktif, melebihi alokasi, kelas tak
// terpetakan) dilewati dan dilaporkan. apply=false = pratinjau: dihitung dalam transaksi lalu dibatalkan.
func (s *Service) Copy(ctx context.Context, actor identity.Identity, req CopyRequest, semQ, semH string, apply bool) (*CopyReport, error) {
	schoolID, err := writer(actor, req.SchoolID)
	if err != nil {
		return nil, err
	}
	target, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	src, err := s.repo.SemesterByID(ctx, schoolID, req.SourceSemesterID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if src == nil {
		return nil, notFound("Semester asal")
	}
	if src.ID == target.ID {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "source_semester_id", Message: "tidak boleh sama dengan semester tujuan"}})
	}
	rows, err := s.repo.ListAssignments(ctx, AssignmentFilter{SchoolID: schoolID, SemesterID: src.ID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	sources := make([]CopySource, 0, len(rows))
	teacherIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		sources = append(sources, CopySource{TeacherID: r.TeacherID, TeacherName: r.TeacherName, ClassID: r.ClassID,
			ClassName: r.ClassName, SubjectID: r.SubjectID, SubjectName: r.SubjectName, Hours: r.HoursPerWeek,
			Role: r.Role, Notes: r.Notes})
		teacherIDs = append(teacherIDs, r.TeacherID)
	}
	var duties []DutyRow
	if req.IncludeDuties == nil || *req.IncludeDuties {
		if duties, err = s.repo.ListDuties(ctx, schoolID, src.ID, nil); err != nil {
			return nil, apperror.Internal(err)
		}
		for _, d := range duties {
			teacherIDs = append(teacherIDs, d.TeacherID)
		}
	}

	b, err := s.newBatch(ctx, schoolID, target, actor.UserID)
	if err != nil {
		return nil, err
	}
	if err := b.loadTeachers(ctx, teacherIDs); err != nil {
		return nil, err
	}
	targetClasses := make([]ClassInfo, 0, len(b.classes))
	for _, c := range b.classes {
		targetClasses = append(targetClasses, c)
	}
	sameYear := src.AcademicYearID == target.AcademicYearID
	plans, unmappedRows, unmapped := MapClasses(sources, sameYear, targetClasses)

	report := &CopyReport{Source: semRef(src), Target: semRef(target), CrossYear: !sameYear, Applied: apply,
		UnmappedClasses: append([]string{}, unmapped...),
		Assignments:     CopySection{Items: []CopyItem{}}, Duties: CopySection{Items: []CopyItem{}}}
	if report.UnmappedClasses == nil {
		report.UnmappedClasses = []string{}
	}
	for _, u := range unmappedRows {
		report.Assignments.Skipped++
		report.Assignments.Items = append(report.Assignments.Items, CopyItem{
			Teacher: Ref{ID: u.TeacherID, Name: u.TeacherName}, SourceClass: u.ClassName,
			Subject: Ref{ID: u.SubjectID, Name: u.SubjectName}, HoursPerWeek: u.Hours, Role: u.Role,
			Status: "skipped", Reason: SkipUnmappedClass, Message: "Kelas " + u.ClassName + " tidak ada di tahun pelajaran tujuan"})
	}

	pairs := make([]Pair, 0, len(plans))
	for _, p := range plans {
		pairs = append(pairs, Pair{ClassID: p.TargetClass.ID, SubjectID: p.SubjectID})
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.lockPairs(ctx, target.ID, pairs); err != nil {
			return err
		}
		for _, p := range plans {
			item := CopyItem{Teacher: Ref{ID: p.TeacherID, Name: p.TeacherName}, SourceClass: p.ClassName,
				TargetClass: &Ref{ID: p.TargetClass.ID, Name: p.TargetClass.Name}, Subject: Ref{ID: p.SubjectID, Name: p.SubjectName},
				HoursPerWeek: p.Hours, Role: p.Role, Status: "copied"}
			in := AssignmentRequest{TeacherID: p.TeacherID, ClassID: p.TargetClass.ID, SubjectID: p.SubjectID,
				HoursPerWeek: p.Hours, Role: p.Role}
			if p.Notes != nil {
				in.Notes = *p.Notes
			}
			if _, err := b.add(ctx, in); err != nil {
				if ae, ok := apperror.As(err); !ok || ae.Code == apperror.CodeInternal {
					return err
				}
				item.Status, item.Reason, item.Message = "skipped", skipReason(err), errorMessage(err)
				report.Assignments.Skipped++
			} else {
				report.Assignments.Copied++
			}
			report.Assignments.Items = append(report.Assignments.Items, item)
		}
		for _, d := range duties {
			item := CopyItem{Teacher: Ref{ID: d.TeacherID, Name: d.TeacherName}, DutyName: d.Name,
				Equivalent: d.EquivalentHours, Status: "copied"}
			if !b.teachers[d.TeacherID].IsTeacher {
				item.Status, item.Reason, item.Message = "skipped", SkipNotTeacher, "Guru tidak lagi aktif"
			} else {
				nd := &Duty{SchoolID: schoolID, SemesterID: target.ID, TeacherID: d.TeacherID, DutyTypeID: d.DutyTypeID,
					Name: d.Name, EquivalentHours: d.EquivalentHours, Notes: d.Notes, CreatedBy: actor.UserID}
				err := s.tx.Do(ctx, func(ctx context.Context) error { return s.repo.CreateDuty(ctx, nd) })
				switch {
				case errors.Is(err, ErrDuplicate):
					item.Status, item.Reason, item.Message = "skipped", SkipExists, "Tugas tambahan sudah ada"
				case errors.Is(err, ErrInvalid):
					item.Status, item.Reason, item.Message = "skipped", SkipInvalid, "Referensi tidak valid"
				case err != nil:
					return err
				}
			}
			if item.Status == "copied" {
				report.Duties.Copied++
			} else {
				report.Duties.Skipped++
			}
			report.Duties.Items = append(report.Duties.Items, item)
		}
		if !apply {
			return errRollback
		}
		return nil
	})
	if err != nil && !errors.Is(err, errRollback) {
		return nil, internal(err)
	}
	return report, nil
}

func skipReason(err error) string {
	ae, _ := apperror.As(err)
	switch ae.Code {
	case CodeAssignmentExists:
		return SkipExists
	case CodeMainExists:
		return SkipMainExists
	case CodeNotTeacher:
		return SkipNotTeacher
	case CodeSubjectInactive:
		return SkipSubject
	case CodeAllocationExceeded:
		return SkipAllocation
	case CodeClassNotInYear:
		return SkipUnmappedClass
	}
	return SkipInvalid
}
