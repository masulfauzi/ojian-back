package teachingassignment

import (
	"context"
	"sort"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// Workload merekap beban semua guru: JP mengajar + ekuivalensi tugas tambahan, ditandai terhadap
// ambang sekolah (bawaan 24–40 JP). Guru aktif tanpa tugas tetap tampil (0 JP, below).
func (s *Service) Workload(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, semQ, semH string) (*WorkloadResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	set, err := s.settings(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	loads, err := s.repo.Loads(ctx, schoolID, sem.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &WorkloadResponse{Semester: semRef(sem), Thresholds: thresholds(set), Items: make([]WorkloadItem, 0, len(loads))}
	for _, l := range loads {
		it := workloadItem(l, set)
		switch it.Status {
		case LoadBelow:
			res.Summary.Below++
		case LoadAbove:
			res.Summary.Above++
		default:
			res.Summary.OK++
		}
		res.Items = append(res.Items, it)
	}
	res.Summary.Teachers = len(res.Items)
	return res, nil
}

func thresholds(set *Settings) Thresholds {
	return Thresholds{MinWeeklyHours: set.MinWeeklyHours, MaxWeeklyHours: set.MaxWeeklyHours}
}

func workloadItem(l TeacherLoad, set *Settings) WorkloadItem {
	duty := RoundHours(l.DutyHours)
	total := RoundHours(float64(l.TeachingHours) + duty)
	return WorkloadItem{Teacher: TeacherRef{ID: l.TeacherID, Name: l.Name, Username: l.Username},
		TeachingHours: l.TeachingHours, DutyHours: duty, TotalHours: total, Assignments: l.Assignments,
		Classes: l.Classes, Status: LoadStatus(total, set.MinWeeklyHours, set.MaxWeeklyHours)}
}

// Matrix menyusun matriks kelas × mapel: alokasi, JP terbagi, status, dan guru per sel.
func (s *Service) Matrix(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, semQ, semH string) (*MatrixResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	states, subjects, err := s.pairStates(ctx, schoolID, sem)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListAssignments(ctx, AssignmentFilter{SchoolID: schoolID, SemesterID: sem.ID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	classes, err := s.repo.Classes(ctx, schoolID, sem.AcademicYearID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	byPair := map[Pair][]MatrixTeacher{}
	for _, r := range rows {
		p := Pair{ClassID: r.ClassID, SubjectID: r.SubjectID}
		byPair[p] = append(byPair[p], MatrixTeacher{ID: r.TeacherID, Name: r.TeacherName, Hours: r.HoursPerWeek, Role: r.Role})
	}
	res := &MatrixResponse{Semester: semRef(sem), Classes: make([]ClassRef, 0, len(classes)), Subjects: []SubjectRef{},
		Cells: make([]MatrixCell, 0, len(states))}
	for _, c := range classes {
		res.Classes = append(res.Classes, ClassRef{ID: c.ID, Name: c.Name, GradeLevel: c.GradeLevel})
	}
	used := map[uuid.UUID]bool{}
	for _, st := range states {
		p := Pair{ClassID: st.Class.ID, SubjectID: st.SubjectID}
		teachers := byPair[p]
		if teachers == nil {
			teachers = []MatrixTeacher{}
		}
		sort.SliceStable(teachers, func(i, j int) bool { return teachers[i].Role == RoleMain && teachers[j].Role != RoleMain })
		res.Cells = append(res.Cells, MatrixCell{ClassID: st.Class.ID, SubjectID: st.SubjectID, Allocated: st.Allocated,
			Assigned: st.Assigned, Status: st.Status, Teachers: teachers})
		used[st.SubjectID] = true
	}
	for id := range used {
		sb := subjects[id]
		res.Subjects = append(res.Subjects, SubjectRef{ID: sb.ID, Code: sb.Code, Name: sb.Name})
	}
	sort.Slice(res.Subjects, func(i, j int) bool { return res.Subjects[i].Name < res.Subjects[j].Name })
	return res, nil
}

// MyAssignments: tugas mengajar guru yang login pada semester kerja.
func (s *Service) MyAssignments(ctx context.Context, actor identity.Identity, semQ, semH string) (*AssignmentListResponse, error) {
	schoolID, err := mine(actor)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListAssignments(ctx, AssignmentFilter{SchoolID: schoolID, SemesterID: sem.ID, TeacherID: &actor.UserID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &AssignmentListResponse{Semester: semRef(sem), Items: make([]AssignmentResponse, 0, len(rows))}
	for i := range rows {
		res.Items = append(res.Items, toAssignment(&rows[i]))
	}
	return res, nil
}

// MyWorkload: tugas mengajar, tugas tambahan, dan total beban guru yang login.
func (s *Service) MyWorkload(ctx context.Context, actor identity.Identity, semQ, semH string) (*MyWorkloadResponse, error) {
	schoolID, err := mine(actor)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	set, err := s.settings(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListAssignments(ctx, AssignmentFilter{SchoolID: schoolID, SemesterID: sem.ID, TeacherID: &actor.UserID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	duties, err := s.repo.ListDuties(ctx, schoolID, sem.ID, &actor.UserID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	teachers, err := s.repo.Teachers(ctx, schoolID, []uuid.UUID{actor.UserID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	me := teachers[actor.UserID]
	l := TeacherLoad{TeacherID: actor.UserID, Name: me.Name, Username: me.Username}
	res := &MyWorkloadResponse{Semester: semRef(sem), Thresholds: thresholds(set),
		Assignments: make([]AssignmentResponse, 0, len(rows)), Duties: make([]DutyResponse, 0, len(duties))}
	for i := range rows {
		l.TeachingHours += int(rows[i].HoursPerWeek)
		res.Assignments = append(res.Assignments, toAssignment(&rows[i]))
	}
	for i := range duties {
		l.DutyHours += duties[i].EquivalentHours
		res.Duties = append(res.Duties, toDuty(&duties[i]))
	}
	it := workloadItem(l, set)
	res.Teacher, res.TeachingHours, res.DutyHours, res.TotalHours, res.Status = it.Teacher, it.TeachingHours,
		it.DutyHours, it.TotalHours, it.Status
	return res, nil
}
