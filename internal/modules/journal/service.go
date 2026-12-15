package journal

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/idtime"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

// Kode error jurnal (issue-jurnal.md).
const (
	CodeDateFuture      apperror.Code = "JOURNAL_DATE_FUTURE"
	CodeDateTooOld      apperror.Code = "JOURNAL_DATE_TOO_OLD"
	CodeOutsideSemester apperror.Code = "JOURNAL_DATE_OUTSIDE_SEMESTER"
	CodeNotSchoolDay    apperror.Code = "NOT_SCHOOL_DAY"
	CodePeriodInvalid   apperror.Code = "JOURNAL_PERIOD_INVALID"
	CodeClassScope      apperror.Code = "CLASS_NOT_IN_SEMESTER"
	CodePeriodOverlap   apperror.Code = "JOURNAL_PERIOD_OVERLAP"
	CodeLocked          apperror.Code = "JOURNAL_LOCKED"
	CodeExportTooLarge  apperror.Code = "EXPORT_TOO_LARGE"
)

// menuReports: pemegang journal_reports.view (admin) membaca jurnal semua guru di sekolahnya.
const menuReports = "journal_reports"

func unprocessable(code apperror.Code, msg string) error {
	return apperror.Coded(code, http.StatusUnprocessableEntity, msg)
}

// SubjectChecker memeriksa mapel aktif milik sekolah (modul subject).
type SubjectChecker interface {
	IsUsable(ctx context.Context, schoolID, subjectID uuid.UUID) (bool, error)
}

type PermissionChecker interface {
	HasPermission(ctx context.Context, roleID uuid.UUID, menuCode, action string) (bool, error)
}

// Service berisi aturan jurnal mengajar. "Hari ini" adalah tanggal lokal sekolah dari Clock.
type Service struct {
	repo     Repository
	subjects SubjectChecker
	perms    PermissionChecker
	clock    clock.Clock
	maxRows  int
	// assignments (opsional) dipasang lewat UseAssignments.
	assignments AssignmentSource
}

func NewService(repo Repository, subjects SubjectChecker, perms PermissionChecker, clk clock.Clock, exportMaxRows int) *Service {
	return &Service{repo: repo, subjects: subjects, perms: perms, clock: clk, maxRows: exportMaxRows}
}

// workCtx adalah konteks satu permintaan: sekolah, semester kerja, pengaturan, zona waktu, hari ini.
type workCtx struct {
	SchoolID uuid.UUID
	School   *SchoolInfo
	Semester *semesterctx.Semester
	Settings *Settings
	Loc      *time.Location
	Today    date.Date
}

func (s *Service) work(ctx context.Context, schoolID uuid.UUID, semesterQuery, semesterHeader string) (*workCtx, error) {
	school, err := s.repo.School(ctx, schoolID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Sekolah tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	sem, err := semesterctx.Resolve(ctx, s.repo, schoolID, semesterQuery, semesterHeader)
	if err != nil {
		return nil, err
	}
	set, err := s.settings(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	loc := loadLocation(school.Timezone)
	return &workCtx{SchoolID: schoolID, School: school, Semester: sem, Settings: set, Loc: loc,
		Today: date.Of(s.clock.Now().In(loc))}, nil
}

func (s *Service) settings(ctx context.Context, schoolID uuid.UUID) (*Settings, error) {
	set, err := s.repo.Settings(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if set == nil {
		return DefaultSettings(schoolID), nil
	}
	return set, nil
}

// editable: tanggal jurnal masih dalam jendela edit (hari ini sampai edit_window_days ke belakang).
func editable(d, today date.Date, windowDays int16) bool {
	return !d.After(today) && !d.Before(date.Of(today.AddDate(0, 0, -int(windowDays))))
}

func writer(actor identity.Identity) (uuid.UUID, error) {
	if actor.SchoolID == nil {
		return uuid.Nil, apperror.Forbidden("Jurnal hanya diisi oleh guru sekolah")
	}
	return *actor.SchoolID, nil
}

// ---- tulis ----

// Create membuat jurnal milik guru yang login (teacher_id tidak diterima dari body).
func (s *Service) Create(ctx context.Context, actor identity.Identity, semQuery, semHeader string, req JournalRequest) (*JournalResponse, error) {
	schoolID, err := writer(actor)
	if err != nil {
		return nil, err
	}
	w, err := s.work(ctx, schoolID, semQuery, semHeader)
	if err != nil {
		return nil, err
	}
	j := &Journal{SchoolID: schoolID, TeacherID: actor.UserID, CreatedBy: actor.UserID}
	if err := s.apply(ctx, w, j, req); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, j); err != nil {
		return nil, mapWriteError(err)
	}
	return s.response(ctx, w, j.ID, false)
}

// Update mengubah jurnal milik sendiri yang masih dalam jendela edit; perubahan divalidasi ulang.
func (s *Service) Update(ctx context.Context, actor identity.Identity, semQuery, semHeader string, id uuid.UUID, req JournalRequest) (*JournalResponse, error) {
	schoolID, err := writer(actor)
	if err != nil {
		return nil, err
	}
	w, err := s.work(ctx, schoolID, semQuery, semHeader)
	if err != nil {
		return nil, err
	}
	row, err := s.own(ctx, actor, schoolID, id)
	if err != nil {
		return nil, err
	}
	if !editable(row.JournalDate, w.Today, w.Settings.EditWindowDays) {
		return nil, locked(w.Settings.EditWindowDays)
	}
	j := row.Journal
	j.UpdatedBy = &actor.UserID
	if err := s.apply(ctx, w, &j, req); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, &j); err != nil {
		return nil, mapWriteError(err)
	}
	return s.response(ctx, w, id, false)
}

// Delete menghapus jurnal milik sendiri yang masih dalam jendela edit.
func (s *Service) Delete(ctx context.Context, actor identity.Identity, id uuid.UUID) error {
	schoolID, err := writer(actor)
	if err != nil {
		return err
	}
	row, err := s.own(ctx, actor, schoolID, id)
	if err != nil {
		return err
	}
	set, err := s.settings(ctx, schoolID)
	if err != nil {
		return err
	}
	today, err := s.today(ctx, schoolID)
	if err != nil {
		return err
	}
	if !editable(row.JournalDate, today, set.EditWindowDays) {
		return locked(set.EditWindowDays)
	}
	if err := s.repo.Delete(ctx, schoolID, id); err != nil {
		return mapReadError(err)
	}
	return nil
}

func locked(days int16) error {
	return apperror.Coded(CodeLocked, http.StatusConflict,
		"Jurnal sudah terkunci (lebih dari "+strconv.Itoa(int(days))+" hari)")
}

// apply memvalidasi isi jurnal dengan urutan aturan issue-jurnal.md lalu mengisi field.
func (s *Service) apply(ctx context.Context, w *workCtx, j *Journal, req JournalRequest) error {
	d, err := date.Parse(req.JournalDate)
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "journal_date", Message: "format tanggal harus YYYY-MM-DD"}})
	}
	if d.After(w.Today) {
		return unprocessable(CodeDateFuture, "Tanggal jurnal tidak boleh setelah hari ini")
	}
	if d.Before(date.Of(w.Today.AddDate(0, 0, -int(w.Settings.EditWindowDays)))) {
		return unprocessable(CodeDateTooOld, "Jurnal hanya dapat diisi paling lama "+
			strconv.Itoa(int(w.Settings.EditWindowDays))+" hari ke belakang")
	}
	if !w.Semester.Contains(d) {
		return unprocessable(CodeOutsideSemester, "Tanggal jurnal di luar semester "+w.Semester.Label())
	}
	school, err := s.repo.IsSchoolDay(ctx, w.SchoolID, d)
	if err != nil {
		return apperror.Internal(err)
	}
	if !school {
		return unprocessable(CodeNotSchoolDay, "Tanggal tersebut bukan hari sekolah")
	}
	if req.PeriodFrom < 1 || req.PeriodTo < req.PeriodFrom || req.PeriodTo > w.Settings.MaxPeriod {
		return unprocessable(CodePeriodInvalid, "Jam ke harus 1 sampai "+strconv.Itoa(int(w.Settings.MaxPeriod))+
			" dan jam akhir tidak sebelum jam awal")
	}
	topic := strings.TrimSpace(req.Topic)
	if n := utf8.RuneCountInString(topic); n < 3 || n > 2000 {
		return apperror.Validation([]apperror.FieldError{{Field: "topic", Message: "materi harus 3 sampai 2000 karakter"}})
	}
	notes := strings.TrimSpace(req.Notes)
	if utf8.RuneCountInString(notes) > 2000 {
		return apperror.Validation([]apperror.FieldError{{Field: "notes", Message: "catatan maksimal 2000 karakter"}})
	}
	usable, err := s.subjects.IsUsable(ctx, w.SchoolID, req.SubjectID)
	if err != nil {
		return apperror.Internal(err)
	}
	if !usable {
		return apperror.Validation([]apperror.FieldError{{Field: "subject_id", Message: "mata pelajaran tidak ditemukan atau nonaktif"}})
	}
	j.SemesterID, j.AcademicYearID = w.Semester.ID, w.Semester.AcademicYearID
	j.ClassID, j.SubjectID, j.JournalDate = req.ClassID, req.SubjectID, d
	j.PeriodFrom, j.PeriodTo, j.Topic = req.PeriodFrom, req.PeriodTo, topic
	j.Notes = nil
	if notes != "" {
		j.Notes = &notes
	}
	return nil
}

func mapWriteError(err error) error {
	switch {
	case errors.Is(err, ErrOverlap):
		return apperror.Coded(CodePeriodOverlap, http.StatusConflict, "Jam ke beririsan dengan jurnal Anda yang lain pada tanggal yang sama")
	case errors.Is(err, ErrClassScope):
		return unprocessable(CodeClassScope, "Kelas tidak ditemukan atau bukan dari tahun pelajaran semester ini")
	case errors.Is(err, ErrOutsideSemester):
		return unprocessable(CodeOutsideSemester, "Tanggal jurnal di luar rentang semester")
	}
	return mapReadError(err)
}

func mapReadError(err error) error {
	if errors.Is(err, ErrNotFound) {
		return apperror.NotFound("Jurnal tidak ditemukan")
	}
	return apperror.Internal(err)
}

// ---- baca ----

// own mengembalikan jurnal milik aktor; milik guru lain dijawab 404 (keberadaan tidak dibocorkan).
func (s *Service) own(ctx context.Context, actor identity.Identity, schoolID, id uuid.UUID) (*Row, error) {
	row, err := s.repo.Find(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) || (err == nil && row.TeacherID != actor.UserID) {
		return nil, apperror.NotFound("Jurnal tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return row, nil
}

// Get mengembalikan jurnal milik sendiri.
func (s *Service) Get(ctx context.Context, actor identity.Identity, id uuid.UUID) (*JournalResponse, error) {
	schoolID, err := writer(actor)
	if err != nil {
		return nil, apperror.NotFound("Jurnal tidak ditemukan")
	}
	if _, err := s.own(ctx, actor, schoolID, id); err != nil {
		return nil, err
	}
	set, err := s.settings(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	w, err := s.lite(ctx, schoolID, set)
	if err != nil {
		return nil, err
	}
	return s.response(ctx, w, id, true)
}

// lite adalah workCtx tanpa semester (untuk detail satu jurnal).
func (s *Service) lite(ctx context.Context, schoolID uuid.UUID, set *Settings) (*workCtx, error) {
	school, err := s.repo.School(ctx, schoolID)
	if err != nil {
		return nil, mapReadError(err)
	}
	loc := loadLocation(school.Timezone)
	return &workCtx{SchoolID: schoolID, School: school, Settings: set, Loc: loc, Today: date.Of(s.clock.Now().In(loc))}, nil
}

func (s *Service) today(ctx context.Context, schoolID uuid.UUID) (date.Date, error) {
	school, err := s.repo.School(ctx, schoolID)
	if err != nil {
		return date.Date{}, mapReadError(err)
	}
	return date.Of(s.clock.Now().In(loadLocation(school.Timezone))), nil
}

func (s *Service) response(ctx context.Context, w *workCtx, id uuid.UUID, withAttendance bool) (*JournalResponse, error) {
	row, err := s.repo.Find(ctx, w.SchoolID, id)
	if err != nil {
		return nil, mapReadError(err)
	}
	res := toResponse(row, w, false)
	if err := s.outside(ctx).flag(&res, row); err != nil {
		return nil, err
	}
	if withAttendance {
		counts, err := s.repo.Attendance(ctx, []uuid.UUID{id}, w.Today)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		res.AttendanceSummary = toSummary(counts[id])
	}
	return &res, nil
}

// Mine adalah daftar jurnal milik guru yang login pada semester kerja.
func (s *Service) Mine(ctx context.Context, actor identity.Identity, q ListQuery) (*ListResponse, int64, error) {
	schoolID, err := writer(actor)
	if err != nil {
		return nil, 0, err
	}
	q.TeacherID = &actor.UserID
	return s.list(ctx, schoolID, q, false)
}

// List adalah daftar jurnal semua guru (admin, journal_reports.view).
func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) (*ListResponse, int64, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, 0, err
	}
	return s.list(ctx, schoolID, q, true)
}

func (s *Service) list(ctx context.Context, schoolID uuid.UUID, q ListQuery, withTeacher bool) (*ListResponse, int64, error) {
	w, err := s.work(ctx, schoolID, q.SemesterID, q.Header)
	if err != nil {
		return nil, 0, err
	}
	f, err := s.filter(w, q.Month, q.From, q.To)
	if err != nil {
		return nil, 0, err
	}
	f.TeacherID, f.ClassID, f.SubjectID, f.Search = q.TeacherID, q.ClassID, q.SubjectID, strings.TrimSpace(q.Search)
	f.Offset, f.Limit = (q.Page-1)*q.Limit, q.Limit
	rows, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, 0, apperror.Internal(err)
	}
	var counts map[uuid.UUID]AttendanceCount
	if q.IncludeAttendance {
		ids := make([]uuid.UUID, len(rows))
		for i := range rows {
			ids[i] = rows[i].ID
		}
		if counts, err = s.repo.Attendance(ctx, ids, w.Today); err != nil {
			return nil, 0, apperror.Internal(err)
		}
	}
	res := &ListResponse{Semester: semesterRef(w.Semester), Items: make([]JournalResponse, 0, len(rows))}
	check := s.outside(ctx)
	for i := range rows {
		item := toResponse(&rows[i], w, withTeacher)
		if err := check.flag(&item, &rows[i]); err != nil {
			return nil, 0, err
		}
		if counts != nil {
			item.AttendanceSummary = toSummary(counts[rows[i].ID])
		}
		res.Items = append(res.Items, item)
	}
	return res, total, nil
}

// filter membentuk rentang tanggal: month (YYYY-MM) atau from/to, selalu di dalam semester.
func (s *Service) filter(w *workCtx, month, fromRaw, toRaw string) (ListFilter, error) {
	f := ListFilter{SchoolID: w.SchoolID, SemesterID: w.Semester.ID}
	if month != "" {
		t, err := time.Parse("2006-01", month)
		if err != nil {
			return f, apperror.Validation([]apperror.FieldError{{Field: "month", Message: "format bulan harus YYYY-MM"}})
		}
		from, to := date.Of(t), date.Of(t.AddDate(0, 1, -1))
		f.From, f.To = &from, &to
		return f, nil
	}
	for field, raw := range map[string]string{"from": fromRaw, "to": toRaw} {
		if raw == "" {
			continue
		}
		d, err := date.Parse(raw)
		if err != nil {
			return f, apperror.Validation([]apperror.FieldError{{Field: field, Message: "format tanggal harus YYYY-MM-DD"}})
		}
		if !w.Semester.Contains(d) {
			return f, unprocessable(CodeOutsideSemester, "Rentang tanggal harus di dalam semester "+w.Semester.Label())
		}
		if field == "from" {
			f.From = &d
		} else {
			f.To = &d
		}
	}
	return f, nil
}

// Students mengembalikan siswa kelas jurnal beserta status presensi pagi pada tanggal jurnal.
// Pemilik jurnal atau pemegang journal_reports.view di sekolah yang sama; selain itu 404.
func (s *Service) Students(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*StudentsResponse, error) {
	admin, err := s.perms.HasPermission(ctx, actor.RoleID, menuReports, "view")
	if err != nil {
		return nil, apperror.Internal(err)
	}
	var schoolID uuid.UUID
	if admin {
		if schoolID, err = actor.SchoolScope(schoolParam); err != nil {
			return nil, err
		}
	} else if actor.SchoolID != nil {
		schoolID = *actor.SchoolID
	}
	row, err := s.repo.Find(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) || (err == nil && !admin && row.TeacherID != actor.UserID) {
		return nil, apperror.NotFound("Jurnal tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	set, err := s.settings(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	w, err := s.lite(ctx, schoolID, set)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.Students(ctx, &row.Journal)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &StudentsResponse{Journal: toResponse(row, w, admin), Students: make([]StudentItem, 0, len(rows))}
	for _, r := range rows {
		status := r.Status
		if !r.NotRequired { // siswa yang saat itu belum terdaftar tetap null, bukan alpa
			status = StatusOf(r.Status, row.JournalDate, w.Today)
		}
		res.Students = append(res.Students, StudentItem{StudentID: r.StudentID, NIS: r.NIS, Name: r.Name, Status: status,
			Source: r.Source, CheckedInAt: inLoc(r.CheckedInAt, w.Loc), LateMinutes: r.LateMinutes})
		res.Summary.Total++
		if status == nil {
			res.Summary.NotYet++
			continue
		}
		switch *status {
		case "present":
			res.Summary.Present++
		case "late":
			res.Summary.Late++
		case "excused":
			res.Summary.Excused++
		case "sick":
			res.Summary.Sick++
		default:
			res.Summary.Absent++
		}
	}
	return res, nil
}

// StatusOf menerapkan aturan rekap presensi: hari lampau tanpa baris = alpa, hari ini (atau
// mendatang) tanpa baris = null (belum presensi).
func StatusOf(status *string, day, today date.Date) *string {
	if status != nil {
		return status
	}
	if day.Before(today) {
		a := "absent"
		return &a
	}
	return nil
}

// Summary adalah ringkasan jurnal guru yang login pada semester kerja.
func (s *Service) Summary(ctx context.Context, actor identity.Identity, semQuery, semHeader string) (*SummaryResponse, error) {
	schoolID, err := writer(actor)
	if err != nil {
		return nil, err
	}
	w, err := s.work(ctx, schoolID, semQuery, semHeader)
	if err != nil {
		return nil, err
	}
	f := ListFilter{SchoolID: schoolID, SemesterID: w.Semester.ID, TeacherID: &actor.UserID}
	months, err := s.repo.SummaryByMonth(ctx, f)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	classes, err := s.repo.SummaryByClassSubject(ctx, f)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &SummaryResponse{Semester: semesterRef(w.Semester), ByMonth: []MonthSummary{}, ByClasses: []ClassSubjectSummary{}}
	for _, m := range months {
		res.Meetings += m.Meetings
		res.Periods += m.Periods
		res.ByMonth = append(res.ByMonth, MonthSummary{Month: m.Key, Meetings: m.Meetings, Periods: m.Periods})
	}
	for _, c := range classes {
		res.ByClasses = append(res.ByClasses, ClassSubjectSummary{Class: Ref{ID: c.ClassID, Name: c.ClassName},
			Subject: Ref{ID: c.SubjectID, Name: c.SubjectName}, Meetings: c.Meetings, Periods: c.Periods})
	}
	return res, nil
}

// ---- pengaturan ----

func (s *Service) GetSettings(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID) (*SettingsResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	set, err := s.settings(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	return toSettingsResponse(set), nil
}

// UpdateSettings menyimpan pengaturan (upsert: baris dibuat bila belum ada).
func (s *Service) UpdateSettings(ctx context.Context, actor identity.Identity, req SettingsRequest) (*SettingsResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	set := &Settings{SchoolID: schoolID, MaxPeriod: req.MaxPeriod, EditWindowDays: *req.EditWindowDays,
		ScheduleMinOccurrences: req.ScheduleMinOccurrences, PrincipalName: optional(req.PrincipalName),
		PrincipalNIP: optional(req.PrincipalNIP), ReportCity: optional(req.ReportCity)}
	if err := s.repo.UpsertSettings(ctx, set); err != nil {
		return nil, apperror.Internal(err)
	}
	return s.GetSettings(ctx, actor, &schoolID)
}

// ---- helper ----

func toResponse(r *Row, w *workCtx, withTeacher bool) JournalResponse {
	res := JournalResponse{ID: r.ID, JournalDate: r.JournalDate, DayOfWeek: r.DayOfWeek, DayName: idtime.DayName(int(r.DayOfWeek)),
		PeriodFrom: r.PeriodFrom, PeriodTo: r.PeriodTo, Periods: int(r.PeriodTo-r.PeriodFrom) + 1,
		Class: Ref{ID: r.ClassID, Name: r.ClassName}, Subject: Ref{ID: r.SubjectID, Name: r.SubjectName},
		Topic: r.Topic, Notes: r.Notes, Editable: editable(r.JournalDate, w.Today, w.Settings.EditWindowDays),
		CreatedAt: r.CreatedAt.In(w.Loc), UpdatedAt: r.UpdatedAt.In(w.Loc)}
	if withTeacher {
		res.Teacher = &Ref{ID: r.TeacherID, Name: r.TeacherName}
	}
	return res
}

func toSummary(c AttendanceCount) *AttendanceSummary {
	return &AttendanceSummary{Total: c.Total, Present: c.Present, Late: c.Late, Excused: c.Excused, Sick: c.Sick,
		Absent: c.Absent, NotYet: c.NotYet}
}

func semesterRef(s *semesterctx.Semester) SemesterRef {
	return SemesterRef{ID: s.ID, Term: s.Term, AcademicYear: s.AcademicYear, StartDate: s.StartDate, EndDate: s.EndDate,
		IsActive: s.IsActive}
}

func toSettingsResponse(s *Settings) *SettingsResponse {
	return &SettingsResponse{SchoolID: s.SchoolID, MaxPeriod: s.MaxPeriod, EditWindowDays: s.EditWindowDays,
		ScheduleMinOccurrences: s.ScheduleMinOccurrences, PrincipalName: s.PrincipalName, PrincipalNIP: s.PrincipalNIP,
		ReportCity: s.ReportCity}
}

var locations sync.Map

func loadLocation(name string) *time.Location {
	if v, ok := locations.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "" {
		loc, _ = time.LoadLocation("Asia/Jakarta")
	}
	locations.Store(name, loc)
	return loc
}

func inLoc(t *time.Time, loc *time.Location) *time.Time {
	if t == nil {
		return nil
	}
	v := t.In(loc)
	return &v
}

func optional(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}
