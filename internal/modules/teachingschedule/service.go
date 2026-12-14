package teachingschedule

import (
	"context"
	"errors"
	"net/http"
	"sort"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/idtime"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

// CodeOverlap: slot beririsan dengan slot lain milik guru yang sama.
const CodeOverlap apperror.Code = "SCHEDULE_OVERLAP"

// SubjectChecker memeriksa mapel aktif milik sekolah (modul subject).
type SubjectChecker interface {
	IsUsable(ctx context.Context, schoolID, subjectID uuid.UUID) (bool, error)
}

type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Service berisi jadwal mengajar: generator dari jurnal, koreksi manual, dan tampilan per kelas.
type Service struct {
	repo     Repository
	subjects SubjectChecker
	tx       Transactor
	clock    clock.Clock
}

func NewService(repo Repository, subjects SubjectChecker, tx Transactor, clk clock.Clock) *Service {
	return &Service{repo: repo, subjects: subjects, tx: tx, clock: clk}
}

func overlapErr() error {
	return apperror.Coded(CodeOverlap, http.StatusConflict, "Slot jadwal beririsan dengan jadwal lain milik guru yang sama")
}

// scope: mine = guru untuk dirinya sendiri; selain itu admin (SchoolScope).
func scope(actor identity.Identity, schoolParam *uuid.UUID, mine bool) (uuid.UUID, error) {
	if mine {
		if actor.SchoolID == nil {
			return uuid.Nil, apperror.Forbidden("Jadwal mengajar hanya untuk guru sekolah")
		}
		return *actor.SchoolID, nil
	}
	return actor.SchoolScope(schoolParam)
}

func (s *Service) semester(ctx context.Context, schoolID uuid.UUID, q, h string) (*semesterctx.Semester, error) {
	return semesterctx.Resolve(ctx, s.repo, schoolID, q, h)
}

// ---- daftar ----

// List: mine = jadwal guru yang login; admin dengan filter teacher_id, class_id, day_of_week.
func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery, mine bool) (*ListResponse, error) {
	schoolID, err := scope(actor, q.SchoolID, mine)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, q.SemesterID, q.Header)
	if err != nil {
		return nil, err
	}
	f := ListFilter{SchoolID: schoolID, SemesterID: sem.ID, TeacherID: q.TeacherID, ClassID: q.ClassID, DayOfWeek: q.DayOfWeek}
	if mine {
		f.TeacherID = &actor.UserID
	}
	rows, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &ListResponse{Semester: semRef(sem), Items: make([]SlotResponse, 0, len(rows))}
	for i := range rows {
		res.Items = append(res.Items, toSlot(&rows[i]))
	}
	return res, nil
}

// ClassSchedule: jadwal semua guru untuk satu kelas, dikelompokkan per hari. Dua guru pada jam
// yang sama ditampilkan apa adanya.
func (s *Service) ClassSchedule(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, classID uuid.UUID, semQ, semH string) (*ClassScheduleResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.List(ctx, ListFilter{SchoolID: schoolID, SemesterID: sem.ID, ClassID: &classID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &ClassScheduleResponse{Semester: semRef(sem), Class: Ref{ID: classID}, Days: []DayGroup{}}
	if len(rows) == 0 {
		names, err := s.repo.Names(ctx, nil, []uuid.UUID{classID}, nil)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		name, ok := names.Classes[classID]
		if !ok {
			return nil, apperror.NotFound("Kelas tidak ditemukan")
		}
		res.Class.Name = name
		return res, nil
	}
	res.Class.Name = rows[0].ClassName
	for i := range rows {
		r := &rows[i]
		if n := len(res.Days); n == 0 || res.Days[n-1].DayOfWeek != r.DayOfWeek {
			res.Days = append(res.Days, DayGroup{DayOfWeek: r.DayOfWeek, DayName: idtime.DayName(int(r.DayOfWeek)), Slots: []SlotResponse{}})
		}
		day := &res.Days[len(res.Days)-1]
		day.Slots = append(day.Slots, toSlot(r))
	}
	return res, nil
}

// ---- generator ----

type plan struct {
	teacher  uuid.UUID
	accepted []Candidate
	rejected []Rejected
}

func (s *Service) prepare(ctx context.Context, actor identity.Identity, req GenerateRequest, mine bool, semQ, semH string) (uuid.UUID, *semesterctx.Semester, []uuid.UUID, int, error) {
	schoolID, err := scope(actor, req.SchoolID, mine)
	if err != nil {
		return uuid.Nil, nil, nil, 0, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return uuid.Nil, nil, nil, 0, err
	}
	min := req.MinOccurrences
	if min == 0 {
		if min, err = s.repo.MinOccurrences(ctx, schoolID); err != nil {
			return uuid.Nil, nil, nil, 0, apperror.Internal(err)
		}
	}
	var teachers []uuid.UUID
	switch {
	case mine:
		teachers = []uuid.UUID{actor.UserID}
	case len(req.TeacherIDs) > 0:
		teachers = dedupe(req.TeacherIDs)
	default:
		if teachers, err = s.repo.GenerationTeachers(ctx, schoolID, sem.ID); err != nil {
			return uuid.Nil, nil, nil, 0, apperror.Internal(err)
		}
	}
	return schoolID, sem, teachers, min, nil
}

// compute menjalankan generator murni untuk satu guru.
func compute(entries []Entry, retained []Slot, min int) plan {
	pass, below := ApplyThreshold(BuildCandidates(entries), min)
	accepted, conflicts := ResolveConflicts(pass, retained)
	return plan{accepted: accepted, rejected: append(below, conflicts...)}
}

// Preview menghitung hasil generate tanpa menyimpan.
func (s *Service) Preview(ctx context.Context, actor identity.Identity, req GenerateRequest, mine bool, semQ, semH string) (*PreviewResponse, error) {
	schoolID, sem, teachers, min, err := s.prepare(ctx, actor, req, mine, semQ, semH)
	if err != nil {
		return nil, err
	}
	res := &PreviewResponse{Semester: semRef(sem), MinOccurrences: min, Accepted: []CandidateView{}, Rejected: []CandidateView{}}
	if len(teachers) == 0 {
		return res, nil
	}
	entries, err := s.repo.Entries(ctx, schoolID, sem.ID, teachers)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	byTeacher := groupEntries(entries)
	var accepted []Candidate
	var rejected []Rejected
	for _, t := range teachers {
		retained, err := s.repo.Retained(ctx, t, sem.ID)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		p := compute(byTeacher[t], retained, min)
		accepted = append(accepted, p.accepted...)
		rejected = append(rejected, p.rejected...)
	}
	names, err := s.names(ctx, append(append([]Candidate{}, accepted...), rejectedCandidates(rejected)...))
	if err != nil {
		return nil, err
	}
	for _, c := range accepted {
		res.Accepted = append(res.Accepted, view(c, names))
	}
	sort.SliceStable(rejected, func(i, j int) bool {
		if rejected[i].DayOfWeek != rejected[j].DayOfWeek {
			return rejected[i].DayOfWeek < rejected[j].DayOfWeek
		}
		return rejected[i].PeriodFrom < rejected[j].PeriodFrom
	})
	for _, r := range rejected {
		v := view(r.Candidate, names)
		v.Reason = r.Reason
		switch {
		case r.Winner != nil:
			v.ConflictWith = &ConflictRef{ClassName: names.Classes[r.Winner.ClassID], PeriodFrom: r.Winner.PeriodFrom, PeriodTo: r.Winner.PeriodTo}
		case r.WinnerSlot != nil:
			id := r.WinnerSlot.ID
			v.ConflictWith = &ConflictRef{ScheduleID: &id, PeriodFrom: r.WinnerSlot.PeriodFrom, PeriodTo: r.WinnerSlot.PeriodTo}
		}
		res.Rejected = append(res.Rejected, v)
	}
	return res, nil
}

// Generate menerapkan hasil generator per (guru, semester) dalam satu transaksi dengan advisory
// lock: slot manual dan terkunci dipertahankan, slot generated lama diganti.
func (s *Service) Generate(ctx context.Context, actor identity.Identity, req GenerateRequest, mine bool, semQ, semH string) (*GenerateResponse, error) {
	schoolID, sem, teachers, min, err := s.prepare(ctx, actor, req, mine, semQ, semH)
	if err != nil {
		return nil, err
	}
	if actor.SchoolID == nil {
		return nil, apperror.Forbidden("Generate jadwal hanya oleh pengguna sekolah")
	}
	res := &GenerateResponse{Semester: semRef(sem), MinOccurrences: min, Teachers: len(teachers)}
	for _, t := range teachers {
		var stat *GenerateResponse
		for attempt := 0; attempt < 2; attempt++ {
			if stat, err = s.generateTeacher(ctx, actor, schoolID, sem, t, min); !errors.Is(err, ErrOverlap) {
				break
			}
		}
		if errors.Is(err, ErrOverlap) {
			return nil, overlapErr()
		}
		if err != nil {
			return nil, apperror.Internal(err)
		}
		res.Created += stat.Created
		res.Removed += stat.Removed
		res.RejectedBelowThreshold += stat.RejectedBelowThreshold
		res.RejectedConflict += stat.RejectedConflict
	}
	return res, nil
}

func (s *Service) generateTeacher(ctx context.Context, actor identity.Identity, schoolID uuid.UUID, sem *semesterctx.Semester, teacher uuid.UUID, min int) (*GenerateResponse, error) {
	stat := &GenerateResponse{}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.LockTeacherSemester(ctx, teacher, sem.ID); err != nil {
			return err
		}
		retained, err := s.repo.Retained(ctx, teacher, sem.ID)
		if err != nil {
			return err
		}
		if stat.Removed, err = s.repo.DeleteGenerated(ctx, teacher, sem.ID); err != nil {
			return err
		}
		entries, err := s.repo.Entries(ctx, schoolID, sem.ID, []uuid.UUID{teacher})
		if err != nil {
			return err
		}
		p := compute(entries, retained, min)
		now := s.clock.Now()
		rows := make([]Schedule, 0, len(p.accepted))
		for _, c := range p.accepted {
			occ, first, last := c.Occurrences, c.FirstDate, c.LastDate
			rows = append(rows, Schedule{SchoolID: schoolID, SemesterID: sem.ID, AcademicYearID: sem.AcademicYearID,
				TeacherID: teacher, ClassID: c.ClassID, SubjectID: c.SubjectID, DayOfWeek: c.DayOfWeek,
				PeriodFrom: c.PeriodFrom, PeriodTo: c.PeriodTo, Source: SourceGenerated, Occurrences: &occ,
				FirstDate: &first, LastDate: &last, GeneratedAt: &now, CreatedBy: actor.UserID})
		}
		if err := s.repo.InsertGenerated(ctx, rows); err != nil {
			return err
		}
		stat.Created = len(rows)
		for _, r := range p.rejected {
			if r.Reason == ReasonBelowThreshold {
				stat.RejectedBelowThreshold++
			} else {
				stat.RejectedConflict++
			}
		}
		return nil
	})
	return stat, err
}

// ---- koreksi manual ----

// Create menambah slot manual. Guru untuk dirinya sendiri; admin untuk guru ber-role teacher.
func (s *Service) Create(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, req SlotRequest, mine bool, semQ, semH string) (*SlotResponse, error) {
	schoolID, err := scope(actor, schoolParam, mine)
	if err != nil {
		return nil, err
	}
	if actor.SchoolID == nil {
		return nil, apperror.Forbidden("Jadwal hanya diubah oleh pengguna sekolah")
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	teacher := actor.UserID
	if !mine {
		if req.TeacherID == nil {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "teacher_id", Message: "wajib diisi"}})
		}
		teacher = *req.TeacherID
		ok, err := s.repo.IsTeacher(ctx, schoolID, teacher)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if !ok {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "teacher_id", Message: "pengguna bukan guru di sekolah ini"}})
		}
	}
	if err := s.validSlot(ctx, schoolID, req.SubjectID, req.PeriodFrom, req.PeriodTo); err != nil {
		return nil, err
	}
	sc := &Schedule{SchoolID: schoolID, SemesterID: sem.ID, AcademicYearID: sem.AcademicYearID, TeacherID: teacher,
		ClassID: req.ClassID, SubjectID: req.SubjectID, DayOfWeek: req.DayOfWeek, PeriodFrom: req.PeriodFrom,
		PeriodTo: req.PeriodTo, Source: SourceManual, IsLocked: req.IsLocked, CreatedBy: actor.UserID}
	if err := s.repo.Create(ctx, sc); err != nil {
		return nil, mapError(err)
	}
	return s.get(ctx, schoolID, sc.ID)
}

// Update mengubah slot (guru: miliknya; admin: semua). Mengubah isi slot menjadikannya manual.
func (s *Service) Update(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req UpdateSlotRequest, mine bool) (*SlotResponse, error) {
	row, err := s.owned(ctx, actor, schoolParam, id, mine)
	if err != nil {
		return nil, err
	}
	sc := row.Schedule
	changed := false
	if req.ClassID != nil && *req.ClassID != sc.ClassID {
		sc.ClassID, changed = *req.ClassID, true
	}
	if req.SubjectID != nil && *req.SubjectID != sc.SubjectID {
		sc.SubjectID, changed = *req.SubjectID, true
	}
	if req.DayOfWeek != nil && *req.DayOfWeek != sc.DayOfWeek {
		sc.DayOfWeek, changed = *req.DayOfWeek, true
	}
	if req.PeriodFrom != nil && *req.PeriodFrom != sc.PeriodFrom {
		sc.PeriodFrom, changed = *req.PeriodFrom, true
	}
	if req.PeriodTo != nil && *req.PeriodTo != sc.PeriodTo {
		sc.PeriodTo, changed = *req.PeriodTo, true
	}
	if req.IsLocked != nil {
		sc.IsLocked = *req.IsLocked
	}
	if changed {
		sc.Source = SourceManual
		if err := s.validSlot(ctx, sc.SchoolID, sc.SubjectID, sc.PeriodFrom, sc.PeriodTo); err != nil {
			return nil, err
		}
	}
	sc.UpdatedBy = &actor.UserID
	if err := s.repo.Update(ctx, &sc); err != nil {
		return nil, mapError(err)
	}
	return s.get(ctx, sc.SchoolID, id)
}

func (s *Service) Delete(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, mine bool) error {
	row, err := s.owned(ctx, actor, schoolParam, id, mine)
	if err != nil {
		return err
	}
	return mapError(s.repo.Delete(ctx, row.SchoolID, id))
}

// owned: guru hanya slot miliknya (lainnya 404); admin slot mana pun di sekolahnya.
func (s *Service) owned(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, mine bool) (*Row, error) {
	schoolID, err := scope(actor, schoolParam, mine)
	if err != nil {
		return nil, err
	}
	if actor.SchoolID == nil {
		return nil, apperror.Forbidden("Jadwal hanya diubah oleh pengguna sekolah")
	}
	row, err := s.repo.Find(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) || (err == nil && mine && row.TeacherID != actor.UserID) {
		return nil, apperror.NotFound("Jadwal tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return row, nil
}

func (s *Service) validSlot(ctx context.Context, schoolID, subjectID uuid.UUID, from, to int16) error {
	if from < 1 || to < from || to > 20 {
		return apperror.Validation([]apperror.FieldError{{Field: "period_to", Message: "jam ke harus 1 sampai 20 dan tidak sebelum jam awal"}})
	}
	ok, err := s.subjects.IsUsable(ctx, schoolID, subjectID)
	if err != nil {
		return apperror.Internal(err)
	}
	if !ok {
		return apperror.Validation([]apperror.FieldError{{Field: "subject_id", Message: "mata pelajaran tidak ditemukan atau nonaktif"}})
	}
	return nil
}

func (s *Service) get(ctx context.Context, schoolID, id uuid.UUID) (*SlotResponse, error) {
	row, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapError(err)
	}
	res := toSlot(row)
	return &res, nil
}

func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrOverlap):
		return overlapErr()
	case errors.Is(err, ErrInvalid):
		return apperror.Coded("CLASS_NOT_IN_SEMESTER", http.StatusUnprocessableEntity,
			"Kelas tidak ditemukan atau bukan dari tahun pelajaran semester ini")
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Jadwal tidak ditemukan")
	}
	return apperror.Internal(err)
}

// ---- helper ----

func groupEntries(entries []Entry) map[uuid.UUID][]Entry {
	out := map[uuid.UUID][]Entry{}
	for _, e := range entries {
		out[e.TeacherID] = append(out[e.TeacherID], e)
	}
	return out
}

func rejectedCandidates(r []Rejected) []Candidate {
	out := make([]Candidate, 0, len(r)*2)
	for _, x := range r {
		out = append(out, x.Candidate)
		if x.Winner != nil {
			out = append(out, *x.Winner)
		}
	}
	return out
}

func (s *Service) names(ctx context.Context, c []Candidate) (*Names, error) {
	var t, cl, sb []uuid.UUID
	for _, x := range c {
		t, cl, sb = append(t, x.TeacherID), append(cl, x.ClassID), append(sb, x.SubjectID)
	}
	n, err := s.repo.Names(ctx, dedupe(t), dedupe(cl), dedupe(sb))
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return n, nil
}

func view(c Candidate, n *Names) CandidateView {
	return CandidateView{TeacherID: c.TeacherID, TeacherName: n.Teachers[c.TeacherID], ClassID: c.ClassID,
		ClassName: n.Classes[c.ClassID], SubjectID: c.SubjectID, SubjectName: n.Subjects[c.SubjectID],
		DayOfWeek: c.DayOfWeek, DayName: idtime.DayName(int(c.DayOfWeek)), PeriodFrom: c.PeriodFrom, PeriodTo: c.PeriodTo,
		Occurrences: c.Occurrences, FirstDate: c.FirstDate, LastDate: c.LastDate}
}

func toSlot(r *Row) SlotResponse {
	return SlotResponse{ID: r.ID, Teacher: Ref{ID: r.TeacherID, Name: r.TeacherName}, Class: Ref{ID: r.ClassID, Name: r.ClassName},
		Subject: Ref{ID: r.SubjectID, Name: r.SubjectName}, DayOfWeek: r.DayOfWeek, DayName: idtime.DayName(int(r.DayOfWeek)),
		PeriodFrom: r.PeriodFrom, PeriodTo: r.PeriodTo, Source: r.Source, IsLocked: r.IsLocked, Occurrences: r.Occurrences,
		FirstDate: r.FirstDate, LastDate: r.LastDate, UpdatedAt: r.UpdatedAt}
}

func semRef(s *semesterctx.Semester) SemesterRef {
	return SemesterRef{ID: s.ID, Term: s.Term, AcademicYear: s.AcademicYear}
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
