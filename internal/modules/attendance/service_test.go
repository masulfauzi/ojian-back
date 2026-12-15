package attendance

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type recKey struct {
	student uuid.UUID
	day     string
}

type fakeRepo struct {
	tz         string
	settings   Settings
	students   map[uuid.UUID]*StudentRef // per user
	schoolDays map[string]uuid.UUID      // tanggal → semester
	classes    map[uuid.UUID]*ClassRef   // per siswa
	records    map[recKey]*Record
	closed     map[string]bool
	required   string     // hari sebelum tanggal ini belum wajib presensi (kosong = semua wajib)
	revoked    []LeaveDay // hasil RevokeLeave
	logs       []Log
}

func (r *fakeRepo) Timezone(context.Context, uuid.UUID) (string, error) { return r.tz, nil }
func (r *fakeRepo) Settings(context.Context, uuid.UUID) (*Settings, error) {
	cp := r.settings
	return &cp, nil
}
func (r *fakeRepo) UpdateSettings(_ context.Context, s *Settings) error { r.settings = *s; return nil }

func (r *fakeRepo) StudentByUser(_ context.Context, userID uuid.UUID) (*StudentRef, error) {
	if s, ok := r.students[userID]; ok {
		return s, nil
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) StudentByID(_ context.Context, schoolID, id uuid.UUID) (*StudentRef, error) {
	for _, s := range r.students {
		if s.ID == id && s.SchoolID == schoolID {
			return s, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) SchoolDays(_ context.Context, _ uuid.UUID, from, to date.Date) ([]SchoolDay, error) {
	out := []SchoolDay{}
	for d := from; !d.After(to); d = date.Of(d.AddDate(0, 0, 1)) {
		if sem, ok := r.schoolDays[d.String()]; ok {
			out = append(out, SchoolDay{Date: d, SemesterID: sem})
		}
	}
	return out, nil
}

func (r *fakeRepo) ClassOf(_ context.Context, studentID, _ uuid.UUID) (*ClassRef, error) {
	if c, ok := r.classes[studentID]; ok {
		return c, nil
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) ClassByID(_ context.Context, _, classID uuid.UUID) (*ClassRef, error) {
	for _, c := range r.classes {
		if c.ID == classID {
			return c, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) Record(_ context.Context, studentID uuid.UUID, d date.Date) (*Record, error) {
	if rec, ok := r.records[recKey{studentID, d.String()}]; ok {
		cp := *rec
		return &cp, nil
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) LeaveOf(_ context.Context, id uuid.UUID) (*LeaveRef, error) {
	return &LeaveRef{ID: id, LeaveType: "sick"}, nil
}

// CheckIn meniru query 9.1: hanya menimpa baris bersumber leave.
func (r *fakeRepo) CheckIn(_ context.Context, in CheckInRow) (*Record, error) {
	k := recKey{in.StudentID, in.Date.String()}
	if old, ok := r.records[k]; ok && old.Source != SourceLeave {
		return nil, nil
	}
	at := in.CheckedInAt
	rec := &Record{StudentID: in.StudentID, AttendanceDate: in.Date, SchoolID: in.SchoolID, SemesterID: in.SemesterID,
		ClassID: in.ClassID, Status: in.Status, Source: SourceSelfie, CheckedInAt: &at, LateMinutes: in.LateMinutes,
		SelfieMediaID: in.SelfieMediaID, Latitude: in.Latitude, Longitude: in.Longitude, DistanceM: in.DistanceM,
		WithinGeofence: in.WithinGeofence}
	r.records[k] = rec
	cp := *rec
	return &cp, nil
}

func (r *fakeRepo) Monthly(_ context.Context, _, studentID uuid.UUID, from, to date.Date) ([]DayRow, error) {
	days, _ := r.SchoolDays(context.Background(), uuid.Nil, from, to)
	out := []DayRow{}
	for _, d := range days {
		row := DayRow{Date: d.Date, NotRequired: d.Date.String() < r.required}
		if rec, ok := r.records[recKey{studentID, d.Date.String()}]; ok {
			row.Status, row.Source = &rec.Status, &rec.Source
		}
		out = append(out, row)
	}
	return out, nil
}

func (r *fakeRepo) Daily(context.Context, DailyFilter) ([]DailyRow, int64, error) { return nil, 0, nil }

func (r *fakeRepo) SaveManual(_ context.Context, rec *Record) error {
	cp := *rec
	cp.Source = SourceAdmin
	r.records[recKey{rec.StudentID, rec.AttendanceDate.String()}] = &cp
	return nil
}

func (r *fakeRepo) DeleteRecord(_ context.Context, studentID uuid.UUID, d date.Date) error {
	delete(r.records, recKey{studentID, d.String()})
	return nil
}

func (r *fakeRepo) IsClosed(_ context.Context, _ uuid.UUID, d date.Date) (bool, error) {
	return r.closed[d.String()], nil
}

func (r *fakeRepo) AddLogs(_ context.Context, logs []Log) error {
	r.logs = append(r.logs, logs...)
	return nil
}

func (r *fakeRepo) Unassigned(context.Context, uuid.UUID, uuid.UUID) ([]UnassignedRow, error) {
	return nil, nil
}
func (r *fakeRepo) ClassSummary(_ context.Context, _, _ uuid.UUID, _ date.Date, ids []uuid.UUID) ([]ClassSummaryRow, error) {
	out := []ClassSummaryRow{}
	for _, c := range r.classes {
		if ids == nil || contains(ids, c.ID) {
			out = append(out, ClassSummaryRow{ClassID: c.ID, ClassName: c.Name, Total: 1})
		}
	}
	return out, nil
}
func (r *fakeRepo) ClassReport(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, date.Date, date.Date, date.Date) ([]ClassReportRow, error) {
	return []ClassReportRow{{Name: "Siswa", Present: 3, Late: 1, Absent: 1, SchoolDays: 5}}, nil
}
func (r *fakeRepo) HomeroomClasses(_ context.Context, _, userID, _ uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	for _, c := range r.classes {
		if c.HomeroomUserID != nil && *c.HomeroomUserID == userID {
			out = append(out, c.ID)
		}
	}
	return out, nil
}
func (r *fakeRepo) SemesterAt(_ context.Context, _ uuid.UUID, d date.Date) (*uuid.UUID, error) {
	for _, sem := range r.schoolDays {
		return &sem, nil
	}
	return nil, nil
}
func (r *fakeRepo) SemesterForMonth(ctx context.Context, s uuid.UUID, _ *uuid.UUID, from, _ date.Date) (*uuid.UUID, error) {
	return r.SemesterAt(ctx, s, from)
}
func (r *fakeRepo) ResetToAbsent(_ context.Context, studentID uuid.UUID, d date.Date) (bool, error) {
	if d.String() < r.required {
		return false, nil
	}
	rec := r.records[recKey{studentID, d.String()}]
	rec.Status, rec.Source = StatusAbsent, SourceSystem
	return true, nil
}
func (r *fakeRepo) CloseTargets(context.Context, time.Time, time.Duration) ([]CloseTarget, error) {
	return nil, nil
}
func (r *fakeRepo) CloseDay(context.Context, uuid.UUID, date.Date) (int, bool, error) {
	return 0, false, nil
}
func (r *fakeRepo) ApplyLeave(_ context.Context, in ApplyLeaveInput, status string) ([]LeaveDay, error) {
	out := []LeaveDay{}
	for d := in.StartDate; !d.After(in.EndDate); d = date.Of(d.AddDate(0, 0, 1)) {
		if _, ok := r.schoolDays[d.String()]; !ok {
			continue
		}
		k := recKey{in.StudentID, d.String()}
		old, exists := r.records[k]
		if exists && old.Status != StatusAbsent {
			continue
		}
		day := LeaveDay{AttendanceDate: d, Inserted: !exists}
		if exists {
			s := old.Status
			day.OldStatus = &s
		}
		id := in.LeaveID
		r.records[k] = &Record{StudentID: in.StudentID, AttendanceDate: d, Status: status, Source: SourceLeave, LeaveRequestID: &id}
		out = append(out, day)
	}
	return out, nil
}
func (r *fakeRepo) RevokeLeave(context.Context, uuid.UUID) ([]LeaveDay, error) {
	return r.revoked, nil
}

func contains(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

type fakeMedia struct{ stored int }

func (m *fakeMedia) StoreSelfie(context.Context, SelfieInput) (uuid.UUID, error) {
	m.stored++
	return uuid.New(), nil
}
func (m *fakeMedia) SignedURL(context.Context, uuid.UUID, uuid.UUID) (string, time.Time, error) {
	return "https://signed", time.Now(), nil
}

// fakePerms: hak per role ("menu.action").
type fakePerms map[uuid.UUID]map[string]bool

func (p fakePerms) HasPermission(_ context.Context, roleID uuid.UUID, menu, action string) (bool, error) {
	return p[roleID][menu+"."+action], nil
}

type noTx struct{}

func (noTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

type fixture struct {
	svc      *Service
	repo     *fakeRepo
	media    *fakeMedia
	clk      *clock.Fake
	student  identity.Identity
	stID     uuid.UUID
	school   uuid.UUID
	sem      uuid.UUID
	admin    identity.Identity
	teacher  identity.Identity
	homeroom identity.Identity
	class    *ClassRef
}

// Senin 19 Oktober 2026, sekolah di WITA (Asia/Makassar).
func newFixture() *fixture {
	f := &fixture{school: uuid.New(), sem: uuid.New(), stID: uuid.New(), media: &fakeMedia{}}
	f.student = identity.Identity{UserID: uuid.New(), RoleID: uuid.New(), SchoolID: &f.school, RoleCode: identity.RoleStudent}
	f.admin = identity.Identity{UserID: uuid.New(), RoleID: uuid.New(), SchoolID: &f.school, RoleCode: "attendance_admin"}
	f.teacher = identity.Identity{UserID: uuid.New(), RoleID: uuid.New(), SchoolID: &f.school, RoleCode: identity.RoleTeacher}
	f.homeroom = identity.Identity{UserID: uuid.New(), RoleID: f.teacher.RoleID, SchoolID: &f.school, RoleCode: identity.RoleTeacher}
	f.class = &ClassRef{ID: uuid.New(), Name: "X-1", HomeroomUserID: &f.homeroom.UserID}
	lat, lng, radius := -5.147665, 119.432732, 150
	f.repo = &fakeRepo{tz: "Asia/Makassar",
		settings: Settings{SchoolID: f.school, WorkDays: WorkDays{1, 2, 3, 4, 5}, OpensAt: TimeOfDay{330}, OnTimeUntil: TimeOfDay{420},
			ClosesAt: TimeOfDay{540}, RequireSelfie: true, GeofenceMode: GeofenceOff, Latitude: &lat, Longitude: &lng,
			GeofenceRadiusM: &radius, MaxGPSAccuracyM: 100, SelfieRetentionDays: 30},
		students:   map[uuid.UUID]*StudentRef{f.student.UserID: {ID: f.stID, SchoolID: f.school, UserID: f.student.UserID, Name: "Siti"}},
		schoolDays: map[string]uuid.UUID{},
		classes:    map[uuid.UUID]*ClassRef{f.stID: f.class},
		records:    map[recKey]*Record{}, closed: map[string]bool{}}
	for _, d := range []string{"2026-10-12", "2026-10-13", "2026-10-14", "2026-10-15", "2026-10-16", "2026-10-19", "2026-10-20"} {
		f.repo.schoolDays[d] = f.sem
	}
	perms := fakePerms{
		f.admin.RoleID:   {"attendance_records.view": true, "attendance_records.create": true},
		f.teacher.RoleID: {"attendance_reports.view": true},
	}
	f.clk = clock.NewFake(f.at("2026-10-19", 6, 45, 0))
	f.svc = NewService(f.repo, f.media, perms, noTx{}, f.clk)
	return f
}

func (f *fixture) at(day string, h, m, s int) time.Time {
	loc, _ := time.LoadLocation("Asia/Makassar")
	d, _ := time.ParseInLocation("2006-01-02", day, loc)
	return d.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(s)*time.Second)
}

func selfie() CheckInInput {
	return CheckInInput{Selfie: []byte("jpeg"), SelfieSize: 4, IP: "10.0.0.1"}
}

func code(t *testing.T, err error) string {
	t.Helper()
	ae, ok := apperror.As(err)
	require.True(t, ok, "harus apperror: %v", err)
	return string(ae.Code)
}

func TestCheckInOrderAndIdempotency(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	teacher := f.teacher
	_, err := f.svc.CheckIn(ctx, teacher, selfie())
	assert.Equal(t, "FORBIDDEN", code(t, err), "bukan siswa")

	f.clk.Set(f.at("2026-10-18", 6, 45, 0)) // Minggu
	_, err = f.svc.CheckIn(ctx, f.student, selfie())
	assert.Equal(t, "NOT_SCHOOL_DAY", code(t, err))

	f.clk.Set(f.at("2026-10-19", 5, 0, 0))
	delete(f.repo.classes, f.stID)
	_, err = f.svc.CheckIn(ctx, f.student, selfie())
	assert.Equal(t, "NO_CLASS", code(t, err), "kelas diperiksa sebelum jendela waktu")
	f.repo.classes[f.stID] = f.class

	_, err = f.svc.CheckIn(ctx, f.student, selfie())
	assert.Equal(t, "ATTENDANCE_NOT_OPEN", code(t, err))
	f.clk.Set(f.at("2026-10-19", 9, 0, 1))
	_, err = f.svc.CheckIn(ctx, f.student, selfie())
	assert.Equal(t, "ATTENDANCE_CLOSED", code(t, err))

	f.clk.Set(f.at("2026-10-19", 7, 12, 3))
	_, err = f.svc.CheckIn(ctx, f.student, CheckInInput{})
	assert.Equal(t, "SELFIE_REQUIRED", code(t, err))

	res, err := f.svc.CheckIn(ctx, f.student, selfie())
	require.NoError(t, err)
	assert.Equal(t, StatusLate, res.Status)
	assert.Equal(t, int16(13), *res.LateMinutes)
	assert.False(t, res.AlreadyCheckedIn)
	_, off := res.CheckedInAt.Zone()
	assert.Equal(t, 8*3600, off, "waktu ditampilkan WITA")
	assert.Nil(t, f.repo.records[recKey{f.stID, "2026-10-19"}].Latitude, "geofence off: lokasi tidak disimpan")

	again, err := f.svc.CheckIn(ctx, f.student, selfie())
	require.NoError(t, err)
	assert.True(t, again.AlreadyCheckedIn)
	assert.Equal(t, res.CheckedInAt, again.CheckedInAt)
	assert.Equal(t, 1, f.media.stored, "selfie kedua tidak disimpan")

	today, err := f.svc.Today(ctx, f.student)
	require.NoError(t, err)
	assert.Equal(t, "done", today.State)
}

func TestCheckInOverridesLeaveRow(t *testing.T) {
	f := newFixture()
	leave := uuid.New()
	f.repo.records[recKey{f.stID, "2026-10-19"}] = &Record{StudentID: f.stID, Status: StatusSick, Source: SourceLeave, LeaveRequestID: &leave}

	today, err := f.svc.Today(context.Background(), f.student)
	require.NoError(t, err)
	assert.Equal(t, "open", today.State, "baris izin tidak membuat state done")
	require.NotNil(t, today.Leave)

	res, err := f.svc.CheckIn(context.Background(), f.student, selfie())
	require.NoError(t, err)
	assert.Equal(t, StatusPresent, res.Status)
	assert.Equal(t, SourceSelfie, f.repo.records[recKey{f.stID, "2026-10-19"}].Source)
}

func TestCheckInGeofence(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	f.repo.settings.GeofenceMode = GeofenceEnforce
	f.repo.settings.RequireSelfie = false
	f64 := func(v float64) *float64 { return &v }

	_, err := f.svc.CheckIn(ctx, f.student, CheckInInput{})
	assert.Equal(t, "LOCATION_REQUIRED", code(t, err))
	_, err = f.svc.CheckIn(ctx, f.student, CheckInInput{Latitude: f64(-5.147665), Longitude: f64(119.432732), Accuracy: f64(250)})
	assert.Equal(t, "LOCATION_INACCURATE", code(t, err))
	_, err = f.svc.CheckIn(ctx, f.student, CheckInInput{Latitude: f64(-5.157665), Longitude: f64(119.432732), Accuracy: f64(20)})
	assert.Equal(t, "OUTSIDE_GEOFENCE", code(t, err))
	ae, _ := apperror.As(err)
	assert.Contains(t, ae.Message, "1112 m", "pesan menyebut jarak")

	f.repo.settings.GeofenceMode = GeofenceFlag
	res, err := f.svc.CheckIn(ctx, f.student, CheckInInput{Latitude: f64(-5.157665), Longitude: f64(119.432732), Accuracy: f64(20)})
	require.NoError(t, err)
	require.NotNil(t, res.WithinGeofence)
	assert.False(t, *res.WithinGeofence, "mode flag diterima dengan tanda")
	assert.Equal(t, 1112, *f.repo.records[recKey{f.stID, "2026-10-19"}].DistanceM)
}

func TestMonthlySummary(t *testing.T) {
	f := newFixture()
	f.clk.Set(f.at("2026-10-19", 6, 0, 0))
	put := func(day, status string) {
		f.repo.records[recKey{f.stID, day}] = &Record{StudentID: f.stID, Status: status, Source: SourceSelfie}
	}
	put("2026-10-12", StatusPresent)
	put("2026-10-13", StatusLate)
	put("2026-10-14", StatusSick)
	// 15 dan 16 tanpa baris → alpa; 19 hari ini belum presensi; 20 mendatang tidak ditampilkan
	res, err := f.svc.Monthly(context.Background(), f.student, "2026-10")
	require.NoError(t, err)
	assert.Len(t, res.Days, 6)
	assert.Nil(t, res.Days[5].Status, "hari ini belum presensi")
	assert.Equal(t, MonthlySummary{SchoolDays: 5, Present: 1, Late: 1, Sick: 1, Absent: 2, AttendancePercent: 40}, res.Summary)

	_, err = f.svc.Monthly(context.Background(), f.student, "10-2026")
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))
}

// Hari sebelum siswa wajib presensi bukan alpa, tetapi presensi yang ada tetap dihitung.
func TestMonthlySkipsDaysBeforeEnrolment(t *testing.T) {
	f := newFixture()
	f.repo.required = "2026-10-15"
	f.repo.records[recKey{f.stID, "2026-10-14"}] = &Record{StudentID: f.stID, Status: StatusPresent, Source: SourceSelfie}
	res, err := f.svc.Monthly(context.Background(), f.student, "2026-10")
	require.NoError(t, err)
	dates := []string{}
	for _, d := range res.Days {
		dates = append(dates, d.Date.String())
	}
	assert.Equal(t, []string{"2026-10-14", "2026-10-15", "2026-10-16", "2026-10-19"}, dates)
	assert.Equal(t, MonthlySummary{SchoolDays: 3, Present: 1, Absent: 2, AttendancePercent: 33.3}, res.Summary)
}

func TestReportsHomeroomRestriction(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	_, err := f.svc.ClassReport(ctx, f.teacher, nil, f.class.ID, "2026-10")
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden), "guru bukan wali kelas")
	res, err := f.svc.ClassReport(ctx, f.homeroom, nil, f.class.ID, "2026-10")
	require.NoError(t, err)
	assert.Equal(t, 80.0, res.Students[0].AttendancePercent)
	_, err = f.svc.ClassReport(ctx, f.admin, nil, f.class.ID, "2026-10")
	require.NoError(t, err, "admin presensi melihat semua kelas")

	_, err = f.svc.StudentReport(ctx, f.teacher, nil, f.stID, "2026-10")
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
	rep, err := f.svc.StudentReport(ctx, f.homeroom, nil, f.stID, "2026-10")
	require.NoError(t, err)
	assert.Equal(t, "X-1", rep.Student.ClassName)

	sum, err := f.svc.SummaryToday(ctx, f.teacher, nil)
	require.NoError(t, err)
	assert.Empty(t, sum.Classes, "guru tanpa perwalian tidak melihat kelas")
	sum, err = f.svc.SummaryToday(ctx, f.homeroom, nil)
	require.NoError(t, err)
	assert.Len(t, sum.Classes, 1)
}

func TestManualCorrectionAndDelete(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	five := int16(5)

	_, err := f.svc.Correct(ctx, f.admin, nil, f.stID, "2026-10-20", CorrectionRequest{Status: StatusPresent, Reason: "x"})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "tanggal mendatang ditolak")
	_, err = f.svc.Correct(ctx, f.admin, nil, f.stID, "2026-10-18", CorrectionRequest{Status: StatusPresent, Reason: "x"})
	assert.Equal(t, "NOT_SCHOOL_DAY", code(t, err))
	_, err = f.svc.Correct(ctx, f.admin, nil, f.stID, "2026-10-16", CorrectionRequest{Status: StatusLate, Reason: "x"})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "late_minutes wajib")

	rec, err := f.svc.Correct(ctx, f.admin, nil, f.stID, "2026-10-16", CorrectionRequest{Status: StatusLate, LateMinutes: &five, Reason: "Konfirmasi wali kelas"})
	require.NoError(t, err)
	assert.Equal(t, SourceAdmin, rec.Source)
	require.Len(t, f.repo.logs, 1)
	assert.Equal(t, ActionCreate, f.repo.logs[0].Action)
	assert.Nil(t, f.repo.logs[0].OldStatus)

	_, err = f.svc.Correct(ctx, f.admin, nil, f.stID, "2026-10-16", CorrectionRequest{Status: StatusPresent, LateMinutes: &five, Reason: "ralat"})
	require.NoError(t, err)
	assert.Nil(t, f.repo.records[recKey{f.stID, "2026-10-16"}].LateMinutes, "late_minutes NULL untuk selain late")
	assert.Equal(t, ActionUpdate, f.repo.logs[1].Action)
	assert.Equal(t, StatusLate, *f.repo.logs[1].OldStatus)

	// Hari sudah ditutup: hapus = ganti alpa sistem.
	f.repo.closed["2026-10-16"] = true
	require.NoError(t, f.svc.Delete(ctx, f.admin, nil, f.stID, "2026-10-16", DeleteRequest{Reason: "salah input"}))
	assert.Equal(t, StatusAbsent, f.repo.records[recKey{f.stID, "2026-10-16"}].Status)
	// Hari belum ditutup: baris dihapus.
	_, err = f.svc.Correct(ctx, f.admin, nil, f.stID, "2026-10-19", CorrectionRequest{Status: StatusPresent, Reason: "manual"})
	require.NoError(t, err)
	require.NoError(t, f.svc.Delete(ctx, f.admin, nil, f.stID, "2026-10-19", DeleteRequest{Reason: "batal"}))
	_, ok := f.repo.records[recKey{f.stID, "2026-10-19"}]
	assert.False(t, ok)
	last := f.repo.logs[len(f.repo.logs)-1]
	assert.Equal(t, ActionDelete, last.Action)
	assert.Nil(t, last.NewStatus)

	// Tanpa hak create tidak boleh menambah baris baru.
	updOnly := identity.Identity{UserID: uuid.New(), RoleID: uuid.New(), SchoolID: &f.school}
	_, err = f.svc.Correct(ctx, updOnly, nil, f.stID, "2026-10-15", CorrectionRequest{Status: StatusPresent, Reason: "x"})
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
}

// TestDeleteBeforeRequired: hari sudah ditutup tetapi siswa belum wajib presensi → baris dihapus.
func TestDeleteBeforeRequired(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	f.repo.required = "2026-10-15"
	for _, day := range []string{"2026-10-14", "2026-10-15"} {
		f.repo.closed[day] = true
		f.repo.records[recKey{f.stID, day}] = &Record{StudentID: f.stID, Status: StatusPresent, Source: SourceAdmin}
		require.NoError(t, f.svc.Delete(ctx, f.admin, nil, f.stID, day, DeleteRequest{Reason: "salah input"}))
	}
	assert.NotContains(t, f.repo.records, recKey{f.stID, "2026-10-14"})
	assert.Equal(t, StatusAbsent, f.repo.records[recKey{f.stID, "2026-10-15"}].Status)
	require.Len(t, f.repo.logs, 2)
	assert.Nil(t, f.repo.logs[0].NewStatus)
	assert.Equal(t, StatusAbsent, *f.repo.logs[1].NewStatus)
}

func TestRevokeLeaveLogs(t *testing.T) {
	f := newFixture()
	f.repo.revoked = []LeaveDay{
		{AttendanceDate: date.MustParse("2026-10-14"), Closed: true},
		{AttendanceDate: date.MustParse("2026-10-15"), Closed: true, Required: true},
		{AttendanceDate: date.MustParse("2026-10-16"), Required: true},
	}
	n, err := f.svc.RevokeLeave(context.Background(), RevokeLeaveInput{SchoolID: f.school, StudentID: f.stID, Reason: "x"})
	require.NoError(t, err)
	assert.Equal(t, 3, n)
	require.Len(t, f.repo.logs, 3)
	assert.Nil(t, f.repo.logs[0].NewStatus, "belum wajib presensi")
	assert.Equal(t, StatusAbsent, *f.repo.logs[1].NewStatus)
	assert.Nil(t, f.repo.logs[2].NewStatus, "belum ditutup")
}

func TestApplyLeaveLogs(t *testing.T) {
	f := newFixture()
	f.repo.records[recKey{f.stID, "2026-10-13"}] = &Record{StudentID: f.stID, Status: StatusAbsent, Source: SourceSystem}
	f.repo.records[recKey{f.stID, "2026-10-14"}] = &Record{StudentID: f.stID, Status: StatusPresent, Source: SourceSelfie}
	n, err := f.svc.ApplyLeave(context.Background(), ApplyLeaveInput{SchoolID: f.school, LeaveID: uuid.New(), StudentID: f.stID,
		LeaveType: "permission", StartDate: date.MustParse("2026-10-12"), EndDate: date.MustParse("2026-10-14"), ActorID: f.admin.UserID})
	require.NoError(t, err)
	assert.Equal(t, 2, n, "hari hadir tidak diubah")
	assert.Equal(t, StatusPresent, f.repo.records[recKey{f.stID, "2026-10-14"}].Status)
	require.Len(t, f.repo.logs, 2)
	assert.Nil(t, f.repo.logs[0].OldStatus, "baris baru")
	assert.Equal(t, StatusAbsent, *f.repo.logs[1].OldStatus, "alpa diubah menjadi izin")
	assert.Equal(t, StatusExcused, *f.repo.logs[1].NewStatus)
	assert.Equal(t, ActionLeave, f.repo.logs[1].Action)
}

func TestUpdateSettingsValidation(t *testing.T) {
	f := newFixture()
	zero := int16(0)
	base := SettingsRequest{WorkDays: []int16{1, 2, 3, 4, 5}, OpensAt: "05:30", OnTimeUntil: "07:00", ClosesAt: "09:00",
		GeofenceMode: GeofenceOff, MaxGPSAccuracyM: 100, SelfieRetentionDay: 30, LeaveMaxDays: 14, LeaveBackdateDays: &zero}
	bad := base
	bad.OnTimeUntil = "05:00"
	_, err := f.svc.UpdateSettings(context.Background(), f.admin, bad)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))
	bad = base
	bad.WorkDays = []int16{1, 1}
	_, err = f.svc.UpdateSettings(context.Background(), f.admin, bad)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))
	bad = base
	bad.GeofenceMode = GeofenceEnforce
	bad.Latitude = nil
	_, err = f.svc.UpdateSettings(context.Background(), f.admin, bad)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))

	ok := base
	ok.WorkDays = []int16{6, 1, 2, 3, 4, 5}
	res, err := f.svc.UpdateSettings(context.Background(), f.admin, ok)
	require.NoError(t, err)
	assert.Equal(t, []int16{1, 2, 3, 4, 5, 6}, res.WorkDays)
	assert.Equal(t, "Asia/Makassar", res.Timezone)
}

// Kepala Sekolah melihat rekap semua kelas walau rolenya tidak punya attendance_records; Wakasek tidak.
func TestReportsPrincipalSeesAllClasses(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	principal := identity.Identity{UserID: uuid.New(), RoleID: f.teacher.RoleID, SchoolID: &f.school, RoleCode: identity.RolePrincipal}
	_, err := f.svc.ClassReport(ctx, principal, nil, f.class.ID, "2026-10")
	require.NoError(t, err)
	_, err = f.svc.StudentReport(ctx, principal, nil, f.stID, "2026-10")
	require.NoError(t, err)
	sum, err := f.svc.SummaryToday(ctx, principal, nil)
	require.NoError(t, err)
	assert.Len(t, sum.Classes, 1)

	other := uuid.New()
	_, err = f.svc.ClassReport(ctx, principal, &other, f.class.ID, "2026-10")
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound), "sekolah lain")

	vice := principal
	vice.RoleCode = identity.RoleVicePrincipalCurriculum
	_, err = f.svc.ClassReport(ctx, vice, nil, f.class.ID, "2026-10")
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
}
