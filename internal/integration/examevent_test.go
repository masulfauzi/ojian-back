//go:build integration

package integration

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/modules/academic"
	"github.com/masulfauzi/ojian-back/internal/modules/attempt"
	"github.com/masulfauzi/ojian-back/internal/modules/examevent"
	"github.com/masulfauzi/ojian-back/internal/modules/schedule"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// ---- adapter uji (padanan internal/app/adapters.go) ----

type eventCalendar struct{ academic *academic.Service }

func (a eventCalendar) Semester(ctx context.Context, schoolID, id uuid.UUID) (*examevent.SemesterInfo, error) {
	s, err := a.academic.Semester(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	return &examevent.SemesterInfo{ID: s.ID, AcademicYearID: s.AcademicYearID, StartDate: s.StartDate, EndDate: s.EndDate}, nil
}

type scheduleEventsAdapter struct{ events *examevent.Service }

func (a scheduleEventsAdapter) Event(ctx context.Context, schoolID, id uuid.UUID) (*schedule.EventInfo, error) {
	e, err := a.events.Info(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	return &schedule.EventInfo{ID: e.ID, SemesterID: e.SemesterID, AcademicYearID: e.AcademicYearID, Name: e.Name,
		Status: e.Status, StartsOn: e.StartsOn, EndsOn: e.EndsOn, Timezone: e.Timezone, ClassIDs: e.ClassIDs}, nil
}

type publishedExams struct{}

func (publishedExams) ExamStatus(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return "published", nil
}

type noDeadlines struct{}

func (noDeadlines) RecalcDeadlines(context.Context, uuid.UUID, *uuid.UUID) error { return nil }

func eventService(db *gorm.DB, clk clock.Clock) *examevent.Service {
	return examevent.NewService(examevent.NewRepository(db), eventCalendar{academic: academic.NewService(academic.NewRepository(db))},
		examevent.StaticPrice(2500), examevent.NoopInvoices{}, database.NewTransactor(db), clk)
}

func adminOf(w *world) identity.Identity {
	return identity.Identity{UserID: w.admin, SchoolID: &w.school, RoleCode: identity.RoleSchoolAdmin}
}

var platformUser = identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}

// activeEvent membuat, mengajukan, dan mengaktifkan event untuk kelas w.class.
func activeEvent(t *testing.T, svc *examevent.Service, w *world, semester uuid.UUID, starts, ends string) *examevent.EventResponse {
	t.Helper()
	ctx := context.Background()
	ev, err := svc.Create(ctx, adminOf(w), examevent.EventRequest{Name: "PAS Uji", Category: "final", SemesterID: semester,
		StartsOn: starts, EndsOn: ends, ClassIDs: []uuid.UUID{w.class}})
	require.NoError(t, err)
	_, err = svc.Submit(ctx, adminOf(w), nil, ev.ID)
	require.NoError(t, err)
	ev, err = svc.ActivateManually(ctx, platformUser, &w.school, ev.ID)
	require.NoError(t, err)
	return ev
}

func TestExamEventSpanAndStatusGuards(t *testing.T) {
	db := openDB(t)
	w := newWorld(t, db, "Asia/Jakarta")
	repo := examevent.NewRepository(db)
	ctx := context.Background()

	mk := func(starts, ends string) *examevent.Event {
		return &examevent.Event{SchoolID: w.school, AcademicYearID: w.year, SemesterID: w.sem1, Name: "Event Uji",
			Category: "midterm", StartsOn: d(starts), EndsOn: d(ends), Status: examevent.StatusDraft, CreatedBy: w.admin}
	}
	// ee_span_check: 31 hari kalender boleh, 32 ditolak.
	require.NoError(t, repo.Create(ctx, mk("2026-10-01", "2026-10-31")))
	assert.ErrorIs(t, repo.Create(ctx, mk("2026-10-01", "2026-11-01")), examevent.ErrInvalid)
	assert.ErrorIs(t, repo.Create(ctx, mk("2026-10-02", "2026-10-01")), examevent.ErrInvalid)

	// Event baru wajib draft; legacy dikecualikan dari batas 31 hari.
	active := mk("2026-10-01", "2026-10-05")
	active.Status = examevent.StatusActive
	var ge *examevent.GuardError
	assert.ErrorAs(t, repo.Create(ctx, active), &ge)
	legacy := mk("2026-08-01", "2026-11-30")
	legacy.IsLegacy, legacy.Status = true, examevent.StatusClosed
	now := time.Now()
	legacy.ActivatedAt, legacy.ClosedAt = &now, &now
	require.NoError(t, repo.Create(ctx, legacy))

	// Lompatan status draft → active ditolak trigger.
	e := mk("2026-10-01", "2026-10-05")
	require.NoError(t, repo.Create(ctx, e))
	assert.ErrorAs(t, repo.UpdateFields(ctx, e.ID, map[string]any{"status": examevent.StatusActive, "activated_at": now}), &ge)

	// Service: 31 hari dan rentang semester.
	svc := eventService(db, clock.NewFake(time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)))
	req := examevent.EventRequest{Name: "PTS", Category: "midterm", SemesterID: w.sem1, StartsOn: "2026-10-01", EndsOn: "2026-11-01"}
	_, err := svc.Create(ctx, adminOf(w), req)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "32 hari")
	req.EndsOn = "2026-10-31"
	_, err = svc.Create(ctx, adminOf(w), req)
	require.NoError(t, err, "31 hari")
}

func TestExamEventSubmitSnapshotAndAutoClose(t *testing.T) {
	db := openDB(t)
	w := newWorld(t, db, "Asia/Jakarta")
	wit := newWorld(t, db, "Asia/Jayapura")
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 11, 1, 1, 0, 0, 0, time.UTC))
	svc := eventService(db, clk)

	// X-1 berisi s1, s2 (aktif) dan out (pindah); noClass tidak berkelas → snapshot 2 siswa.
	ev, err := svc.Create(ctx, adminOf(w), examevent.EventRequest{Name: "PAS Ganjil", Category: "final", SemesterID: w.sem1,
		StartsOn: "2026-11-02", EndsOn: "2026-11-10", ClassIDs: []uuid.UUID{w.class}})
	require.NoError(t, err)
	assert.Equal(t, 2, ev.Summary.ActiveStudents)
	assert.Equal(t, 5000.0, ev.Summary.EstimatedAmount)

	sub, err := svc.Submit(ctx, adminOf(w), nil, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, examevent.StatusAwaitingPayment, sub.Status)
	assert.Equal(t, 2, sub.Summary.RegisteredParticipants)
	assert.Equal(t, 0, sub.Summary.UnregisteredStudents)
	require.NotNil(t, sub.PricePerParticipant)
	assert.Equal(t, 2500.0, *sub.PricePerParticipant)
	students, err := svc.Students(ctx, adminOf(w), nil, ev.ID)
	require.NoError(t, err)
	ids := []uuid.UUID{}
	for _, s := range students {
		ids = append(ids, s.StudentID)
		assert.Equal(t, "snapshot", s.Source)
	}
	assert.ElementsMatch(t, []uuid.UUID{w.s1, w.s2}, ids)

	// Kelas sasaran terkunci setelah diajukan (trigger).
	var ge *examevent.GuardError
	assert.ErrorAs(t, examevent.NewRepository(db).ReplaceClasses(ctx, ev.ID, nil), &ge)

	act, err := svc.ActivateManually(ctx, platformUser, &w.school, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, act.PaidParticipants)

	// Peserta tambahan: siswa tanpa kelas.
	n, err := svc.AddParticipants(ctx, ev.ID, []uuid.UUID{w.noClass}, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	got, err := svc.Get(ctx, adminOf(w), nil, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, 3, got.PaidParticipants)
	_, err = svc.AddParticipants(ctx, ev.ID, []uuid.UUID{w.out}, nil)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "siswa pindah ditolak")

	// Event WIT dengan tanggal sama.
	evWIT := activeEvent(t, svc, wit, wit.sem1, "2026-11-02", "2026-11-10")

	status := func(id uuid.UUID) string {
		var s string
		require.NoError(t, db.Raw(`SELECT status FROM exam_events WHERE id = ?`, id).Row().Scan(&s))
		return s
	}
	// 10 Nov 23:59 WIB: masih hari terakhir di kedua zona? WIT sudah 11 Nov 01:59 → WIT ditutup.
	clk.Set(time.Date(2026, 11, 10, 16, 59, 0, 0, time.UTC))
	_, err = svc.CloseExpired(ctx)
	require.NoError(t, err)
	assert.Equal(t, examevent.StatusActive, status(ev.ID), "WIB masih 10 Nov")
	assert.Equal(t, examevent.StatusClosed, status(evWIT.ID), "WIT sudah 11 Nov")

	clk.Set(time.Date(2026, 11, 10, 17, 1, 0, 0, time.UTC)) // 11 Nov 00:01 WIB
	n, err = svc.CloseExpired(ctx)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, n, 1)
	closed, err := svc.Get(ctx, adminOf(w), nil, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, examevent.StatusClosed, closed.Status)
	require.NotNil(t, closed.ClosedAt)
	n, err = svc.CloseExpired(ctx)
	require.NoError(t, err)
	assert.Zero(t, n, "idempoten")
}

// liveWorld: sekolah dengan semester di sekitar hari ini (jadwal dan pengerjaan memakai jam nyata).
type liveWorld struct {
	*world
	sem, otherClass, late, exam uuid.UUID
}

func newLiveWorld(t *testing.T, db *gorm.DB) *liveWorld {
	t.Helper()
	w := &world{db: db, school: uuid.New(), admin: uuid.New(), year: uuid.New(), class: uuid.New()}
	lw := &liveWorld{world: w, sem: uuid.New(), otherClass: uuid.New(), late: uuid.New(), exam: uuid.New()}
	code := w.school.String()[:8]
	today := time.Now().UTC()
	from, to := today.AddDate(0, 0, -100).Format(date.Layout), today.AddDate(0, 0, 100).Format(date.Layout)
	exec(t, db, `INSERT INTO schools (id, code, name, education_level, timezone) VALUES (?, ?, ?, 'SMA', 'Asia/Jakarta')`,
		w.school, "l"+code, "Sekolah Live "+code)
	exec(t, db, `INSERT INTO users (id, school_id, name, username, password_hash) VALUES (?, ?, 'Admin', ?, 'x')`,
		w.admin, w.school, "adm"+code)
	exec(t, db, `INSERT INTO academic_years (id, school_id, name, start_date, end_date) VALUES (?, ?, ?, ?, ?)`,
		w.year, w.school, fmt.Sprintf("%d/%d", today.Year(), today.Year()+1), from, to)
	exec(t, db, `INSERT INTO semesters (id, school_id, academic_year_id, term, start_date, end_date) VALUES (?, ?, ?, 1, ?, ?)`,
		lw.sem, w.school, w.year, from, to)
	exec(t, db, `INSERT INTO classes (id, school_id, academic_year_id, name, grade_level) VALUES (?, ?, ?, 'X-1', 10), (?, ?, ?, 'X-2', 10)`,
		w.class, w.school, w.year, lw.otherClass, w.school, w.year)
	exec(t, db, `INSERT INTO subjects (id, school_id, code, name) VALUES (?, ?, 'MTK', 'Matematika')`, lw.exam, w.school)
	exec(t, db, `INSERT INTO exams (id, school_id, subject_id, title, status, published_at, created_by)
		VALUES (?, ?, ?, 'PAS Matematika', 'published', now(), ?)`, lw.exam, w.school, lw.exam, w.admin)
	mk := func(i int, class uuid.UUID) uuid.UUID {
		uid, sid := uuid.New(), uuid.New()
		nisn := fmt.Sprintf("%010d", rand.Int63n(1e10))
		exec(t, db, `INSERT INTO users (id, school_id, name, username, password_hash) VALUES (?, ?, ?, ?, 'x')`,
			uid, w.school, fmt.Sprintf("Siswa %d", i), nisn)
		exec(t, db, `INSERT INTO students (id, school_id, user_id, nis, nisn) VALUES (?, ?, ?, ?, ?)`,
			sid, w.school, uid, fmt.Sprintf("N%d", i), nisn)
		exec(t, db, `INSERT INTO class_students (student_id, semester_id, class_id, school_id, academic_year_id)
			VALUES (?, ?, ?, ?, ?)`, sid, lw.sem, class, w.school, w.year)
		return sid
	}
	w.s1, w.s2 = mk(1, w.class), mk(2, w.class)
	return lw
}

func TestScheduleEventGuards(t *testing.T) {
	db := openDB(t)
	w := newLiveWorld(t, db)
	ctx := context.Background()
	events := eventService(db, clock.Real{})
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	now := time.Now().In(jkt)
	today := date.Of(now)
	ev := activeEvent(t, events, w.world, w.sem, today.String(), today.AddDate(0, 0, 10).Format(date.Layout))

	// Siswa yang masuk X-1 setelah event diajukan belum menjadi peserta event.
	w.late = func() uuid.UUID {
		uid, sid := uuid.New(), uuid.New()
		nisn := fmt.Sprintf("%010d", rand.Int63n(1e10))
		exec(t, db, `INSERT INTO users (id, school_id, name, username, password_hash) VALUES (?, ?, 'Siswa Pindahan', ?, 'x')`,
			uid, w.school, nisn)
		exec(t, db, `INSERT INTO students (id, school_id, user_id, nis, nisn) VALUES (?, ?, ?, 'N9', ?)`, sid, w.school, uid, nisn)
		exec(t, db, `INSERT INTO class_students (student_id, semester_id, class_id, school_id, academic_year_id)
			VALUES (?, ?, ?, ?, ?)`, sid, w.sem, w.class, w.school, w.year)
		return sid
	}()

	repo := schedule.NewRepository(db)
	svc := schedule.NewService(repo, publishedExams{}, scheduleEventsAdapter{events: events}, noDeadlines{}, database.NewTransactor(db))
	admin := adminOf(w.world)
	start := now.Truncate(time.Second)
	req := schedule.ScheduleRequest{ExamID: w.exam, ExamEventID: ev.ID, Title: "PAS Matematika X",
		StartsAt: start, EndsAt: start.Add(2 * time.Hour), DurationMinutes: 60}

	// Di luar rentang event: service (validasi) dan trigger (EX001).
	dayBefore := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jkt).Add(-time.Hour)
	outside := req
	outside.StartsAt, outside.EndsAt = dayBefore, dayBefore.Add(2*time.Hour)
	_, err := svc.Create(ctx, admin, outside)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "di luar rentang event")
	var ge *schedule.GuardError
	raw := &schedule.Schedule{SchoolID: w.school, ExamID: w.exam, ExamEventID: ev.ID, SemesterID: w.sem,
		AcademicYearID: w.year, Title: "Langsung", Category: schedule.CategoryMain, StartsAt: dayBefore,
		EndsAt: dayBefore.Add(2 * time.Hour), DurationMinutes: 60, HardDeadline: true, MaxAttempts: 1, TokenLength: 6,
		ScorePolicy: "best", ResultVisibility: "hidden", ReviewVisibility: "hidden", Settings: []byte("{}"),
		Status: schedule.StatusDraft, CreatedBy: w.admin}
	assert.ErrorAs(t, repo.Create(ctx, raw), &ge, "trigger rentang event")

	sc, err := svc.Create(ctx, admin, req)
	require.NoError(t, err)
	assert.Equal(t, w.sem, sc.SemesterID, "semester dari event")
	assert.Equal(t, "active", sc.ExamEventStatus)

	// Kelas di luar kelas sasaran event.
	_, err = svc.SetClasses(ctx, admin, nil, sc.ID, schedule.ClassesRequest{ClassIDs: []uuid.UUID{w.otherClass}})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))
	assert.ErrorAs(t, repo.ReplaceClasses(ctx, sc.ID, []schedule.ScheduleClass{{ScheduleID: sc.ID, ClassID: w.otherClass,
		SchoolID: w.school, AcademicYearID: w.year}}), &ge, "trigger kelas sasaran")
	_, err = svc.SetClasses(ctx, admin, nil, sc.ID, schedule.ClassesRequest{ClassIDs: []uuid.UUID{w.class}})
	require.NoError(t, err)

	// Peserta yang belum terdaftar di event ditolak (service dan trigger).
	_, err = svc.AddParticipant(ctx, admin, nil, sc.ID, schedule.AddParticipantRequest{StudentID: w.late})
	assert.True(t, apperror.HasCode(err, schedule.CodeParticipantNotRegistered))
	assert.ErrorAs(t, repo.CreateParticipants(ctx, []schedule.Participant{{ScheduleID: sc.ID, StudentID: w.late,
		SchoolID: w.school, Source: schedule.SourceManual, Status: schedule.ParticipantEligible}}), &ge, "trigger peserta")

	// Publikasi hanya membentuk peserta terdaftar; sync melaporkan yang dilewati.
	_, err = svc.Publish(ctx, admin, nil, sc.ID)
	require.NoError(t, err)
	parts, err := svc.Participants(ctx, admin, nil, sc.ID)
	require.NoError(t, err)
	assert.Len(t, parts, 2)
	sync, err := svc.SyncParticipants(ctx, admin, nil, sc.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(0), sync.Added)
	assert.Equal(t, int64(1), sync.Unregistered)
	_, err = events.AddParticipants(ctx, ev.ID, []uuid.UUID{w.late}, nil)
	require.NoError(t, err)
	sync, err = svc.SyncParticipants(ctx, admin, nil, sc.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(1), sync.Added)
	assert.Equal(t, int64(0), sync.Unregistered)

	// Pengerjaan: bisa dimulai selama event aktif.
	arepo := attempt.NewRepository(db)
	_, err = arepo.Start(ctx, sc.ID, w.s1, nil, nil)
	require.NoError(t, err)

	// Event ditutup: tidak bisa mulai, tidak bisa membuat jadwal, hasil tetap bisa dibaca.
	require.NoError(t, examevent.NewRepository(db).UpdateFields(ctx, ev.ID,
		map[string]any{"status": examevent.StatusClosed, "closed_at": time.Now()}))
	_, err = arepo.Start(ctx, sc.ID, w.s2, nil, nil)
	assert.ErrorIs(t, err, attempt.ErrNotFound)
	_, err = svc.Create(ctx, admin, req)
	assert.True(t, apperror.HasCode(err, schedule.CodeEventNotActive))
	_, err = svc.Results(ctx, admin, nil, sc.ID)
	require.NoError(t, err)
	got, err := svc.Get(ctx, admin, nil, sc.ID)
	require.NoError(t, err)
	assert.Equal(t, "closed", got.ExamEventStatus)
	// Membatalkan jadwal tetap boleh.
	_, err = svc.Cancel(ctx, admin, nil, sc.ID)
	require.NoError(t, err)
}

// TestLegacyScheduleMigration menjalankan migrasi 000043 turun, menyisipkan jadwal gaya lama, lalu
// migrasi naik — semuanya dalam satu transaksi yang dibatalkan di akhir.
func TestLegacyScheduleMigration(t *testing.T) {
	db := openDB(t)
	read := func(name string) string {
		b, err := os.ReadFile("../../migrations/" + name)
		require.NoError(t, err)
		return string(b)
	}
	down, up := read("000043_add_exam_event_to_schedules.down.sql"), read("000043_add_exam_event_to_schedules.up.sql")

	w := newWorld(t, db, "Asia/Jayapura")
	exam := uuid.New()
	exec(t, db, `INSERT INTO subjects (id, school_id, code, name) VALUES (?, ?, 'IPA', 'IPA')`, exam, w.school)
	exec(t, db, `INSERT INTO exams (id, school_id, subject_id, title, status, published_at, created_by)
		VALUES (?, ?, ?, 'PTS IPA', 'published', now(), ?)`, exam, w.school, exam, w.admin)

	errRollback := fmt.Errorf("rollback")
	err := db.Transaction(func(tx *gorm.DB) error {
		run := func(sql string, args ...any) {
			require.NoError(t, tx.Exec(sql, args...).Error)
		}
		run(down)
		// Jadwal lama: PTS (midterm) dan remedialnya di semester 1, ulangan harian (daily) di semester 2.
		// Waktu WIT: 5 Okt 00:30 WIT = 4 Okt 15:30 UTC → starts_on harus 5 Okt.
		pts, rem, daily := uuid.New(), uuid.New(), uuid.New()
		ins := `INSERT INTO exam_schedules (id, school_id, exam_id, semester_id, academic_year_id, title, category,
			remedial_of_schedule_id, starts_at, ends_at, duration_minutes, status, created_by)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 60, ?, ?)`
		run(ins, pts, w.school, exam, w.sem1, w.year, "PTS IPA", "midterm", nil,
			"2026-10-05 00:30+09", "2026-10-05 02:30+09", "published", w.admin)
		run(ins, rem, w.school, exam, w.sem1, w.year, "Remedial PTS IPA", "remedial", pts,
			"2026-10-12 08:00+09", "2026-10-12 23:30+09", "draft", w.admin)
		run(ins, daily, w.school, exam, w.sem2, w.year, "UH IPA", "daily", nil,
			"2027-02-01 08:00+09", "2027-02-01 10:00+09", "draft", w.admin)
		run(`INSERT INTO exam_schedule_classes (schedule_id, class_id, school_id, academic_year_id) VALUES (?, ?, ?, ?)`,
			pts, w.class, w.school, w.year)
		for _, st := range []uuid.UUID{w.s1, w.s2} {
			run(`INSERT INTO exam_participants (schedule_id, student_id, school_id, class_id) VALUES (?, ?, ?, ?)`,
				pts, st, w.school, w.class)
		}
		run(`INSERT INTO exam_participants (schedule_id, student_id, school_id, class_id) VALUES (?, ?, ?, ?)`,
			rem, w.s1, w.school, w.class)
		run(up)

		type evRow struct {
			ID               uuid.UUID
			SemesterID       uuid.UUID
			Category         string
			StartsOn         date.Date
			EndsOn           date.Date
			Status           string
			IsLegacy         bool
			PaidParticipants int
		}
		var evs []evRow
		require.NoError(t, tx.Raw(`SELECT id, semester_id, category, starts_on, ends_on, status, is_legacy, paid_participants
			FROM exam_events WHERE school_id = ? ORDER BY starts_on`, w.school).Scan(&evs).Error)
		require.Len(t, evs, 2, "satu event legacy per semester")
		s1, s2 := evs[0], evs[1]
		assert.Equal(t, w.sem1, s1.SemesterID)
		assert.True(t, s1.IsLegacy)
		assert.Equal(t, "midterm", s1.Category, "kategori lama seragam (remedial diabaikan)")
		assert.Equal(t, "2026-10-05", s1.StartsOn.String(), "tanggal menurut zona waktu sekolah")
		assert.Equal(t, "2026-10-12", s1.EndsOn.String())
		assert.Equal(t, 2, s1.PaidParticipants)
		assert.Equal(t, "other", s2.Category, "daily → other")
		var today date.Date
		require.NoError(t, tx.Raw(`SELECT (now() AT TIME ZONE 'Asia/Jayapura')::date`).Row().Scan(&today))
		for _, e := range evs {
			want := examevent.StatusActive
			if e.EndsOn.Before(today) {
				want = examevent.StatusClosed
			}
			assert.Equal(t, want, e.Status)
		}

		type schRow struct {
			ID          uuid.UUID
			Category    string
			ExamEventID uuid.UUID
		}
		var rows []schRow
		require.NoError(t, tx.Raw(`SELECT id, category, exam_event_id FROM exam_schedules WHERE school_id = ?`, w.school).
			Scan(&rows).Error)
		got := map[uuid.UUID]schRow{}
		for _, r := range rows {
			got[r.ID] = r
		}
		assert.Equal(t, "main", got[pts].Category)
		assert.Equal(t, "remedial", got[rem].Category)
		assert.Equal(t, "main", got[daily].Category)
		assert.Equal(t, s1.ID, got[pts].ExamEventID)
		assert.Equal(t, s1.ID, got[rem].ExamEventID)
		assert.Equal(t, s2.ID, got[daily].ExamEventID)

		var classes, students int
		require.NoError(t, tx.Raw(`SELECT count(*) FROM exam_event_classes WHERE event_id = ?`, s1.ID).Row().Scan(&classes))
		require.NoError(t, tx.Raw(`SELECT count(*) FROM exam_event_students WHERE event_id = ? AND source = 'legacy'`, s1.ID).
			Row().Scan(&students))
		assert.Equal(t, 1, classes)
		assert.Equal(t, 2, students)

		// Kolom kini wajib dan kategori lama ditolak.
		run(`SAVEPOINT sp`)
		assert.Error(t, tx.Exec(`UPDATE exam_schedules SET category = 'daily' WHERE id = ?`, daily).Error)
		run(`ROLLBACK TO SAVEPOINT sp`)
		return errRollback
	})
	require.ErrorIs(t, err, errRollback)

	// Transaksi dibatalkan: skema tetap versi terbaru.
	var n int
	require.NoError(t, db.Raw(`SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'exam_schedules' AND column_name = 'exam_event_id' AND is_nullable = 'NO'`).Row().Scan(&n))
	assert.Equal(t, 1, n)
}
