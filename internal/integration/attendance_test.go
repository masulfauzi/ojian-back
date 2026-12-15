//go:build integration

// Package integration berisi test terhadap PostgreSQL sungguhan (query, fungsi, constraint).
// Jalankan: TEST_DATABASE_URL=postgres://... go test -tags integration ./internal/integration/
// Database uji harus sudah dimigrasi (migrate up). Test dilewati bila TEST_DATABASE_URL kosong.
package integration

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/masulfauzi/ojian-back/internal/modules/attendance"
	"github.com/masulfauzi/ojian-back/internal/modules/leave"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL kosong; test integrasi dilewati")
	}
	db, err := gorm.Open(postgres.Open(url), &gorm.Config{TranslateError: true, Logger: logger.Discard})
	require.NoError(t, err)
	return db
}

// world adalah satu sekolah uji: tahun 2026/2027 (semester 1: 13 Jul–19 Des, semester 2: 4 Jan–30 Jun),
// kelas X-1 berisi dua siswa aktif, satu siswa tanpa kelas, dan satu siswa nonaktif berkelas. Sekolah,
// siswa, dan keanggotaan kelas terdaftar sebelum semester 1 (lihat registeredAt).
type world struct {
	db                   *gorm.DB
	school, admin        uuid.UUID
	year, sem1, sem2     uuid.UUID
	class                uuid.UUID
	s1, s2, noClass, out uuid.UUID
}

func exec(t *testing.T, db *gorm.DB, sql string, args ...any) {
	t.Helper()
	require.NoError(t, db.Exec(sql, args...).Error, sql)
}

func newWorld(t *testing.T, db *gorm.DB, tz string) *world {
	t.Helper()
	w := &world{db: db, school: uuid.New(), admin: uuid.New(), year: uuid.New(), sem1: uuid.New(), sem2: uuid.New(), class: uuid.New()}
	code := w.school.String()[:8]
	exec(t, db, `INSERT INTO schools (id, code, name, education_level, timezone) VALUES (?, ?, ?, 'SMA', ?)`,
		w.school, "t"+code, "Sekolah Uji "+code, tz)
	exec(t, db, `INSERT INTO users (id, school_id, name, username, password_hash) VALUES (?, ?, 'Admin', ?, 'x')`,
		w.admin, w.school, "adm"+code)
	exec(t, db, `INSERT INTO academic_years (id, school_id, name, start_date, end_date) VALUES (?, ?, '2026/2027', '2026-07-13', '2027-06-30')`,
		w.year, w.school)
	exec(t, db, `INSERT INTO semesters (id, school_id, academic_year_id, term, start_date, end_date) VALUES
		(?, ?, ?, 1, '2026-07-13', '2026-12-19'), (?, ?, ?, 2, '2027-01-04', '2027-06-30')`,
		w.sem1, w.school, w.year, w.sem2, w.school, w.year)
	exec(t, db, `INSERT INTO classes (id, school_id, academic_year_id, name, grade_level) VALUES (?, ?, ?, 'X-1', 10)`,
		w.class, w.school, w.year)
	mk := func(i int, active, inClass bool) uuid.UUID {
		uid, sid := uuid.New(), uuid.New()
		nisn := fmt.Sprintf("%010d", rand.Int63n(1e10))
		exec(t, db, `INSERT INTO users (id, school_id, name, username, password_hash) VALUES (?, ?, ?, ?, 'x')`,
			uid, w.school, fmt.Sprintf("Siswa %d", i), nisn)
		status := "active"
		if !active {
			status = "transferred"
		}
		exec(t, db, `INSERT INTO students (id, school_id, user_id, nis, nisn, status) VALUES (?, ?, ?, ?, ?, ?)`,
			sid, w.school, uid, fmt.Sprintf("N%d", i), nisn, status)
		if inClass {
			for _, sem := range []uuid.UUID{w.sem1, w.sem2} {
				exec(t, db, `INSERT INTO class_students (student_id, semester_id, class_id, school_id, academic_year_id)
					VALUES (?, ?, ?, ?, ?)`, sid, sem, w.class, w.school, w.year)
			}
		}
		return sid
	}
	w.s1, w.s2, w.noClass, w.out = mk(1, true, true), mk(2, true, true), mk(3, true, false), mk(4, false, true)
	w.registeredAt(t, "2026-07-01T01:00:00Z")
	return w
}

// registeredAt mengatur waktu pendaftaran sekolah beserta seluruh siswa dan keanggotaan kelasnya.
func (w *world) registeredAt(t *testing.T, at string) {
	t.Helper()
	exec(t, w.db, `UPDATE schools SET created_at = ? WHERE id = ?`, at, w.school)
	exec(t, w.db, `UPDATE students SET created_at = ? WHERE school_id = ?`, at, w.school)
	exec(t, w.db, `UPDATE class_students SET created_at = ? WHERE school_id = ?`, at, w.school)
}

func d(s string) date.Date { return date.MustParse(s) }

func days(t *testing.T, repo attendance.Repository, w *world, from, to string) []string {
	t.Helper()
	rows, err := repo.SchoolDays(context.Background(), w.school, d(from), d(to))
	require.NoError(t, err)
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Date.String())
	}
	return out
}

func TestSchoolDays(t *testing.T) {
	db := openDB(t)
	w := newWorld(t, db, "Asia/Jakarta")
	repo := attendance.NewRepository(db)

	// Pengaturan dibuat otomatis oleh trigger saat sekolah dibuat; pemetaan TimeOfDay dan work_days.
	set, err := repo.Settings(context.Background(), w.school)
	require.NoError(t, err)
	assert.Equal(t, attendance.WorkDays{1, 2, 3, 4, 5}, set.WorkDays)
	assert.Equal(t, "07:00", set.OnTimeUntil.String())

	// Senin 19 – Minggu 25 Okt: akhir pekan tidak termasuk.
	assert.Equal(t, []string{"2026-10-19", "2026-10-20", "2026-10-21", "2026-10-22", "2026-10-23"},
		days(t, repo, w, "2026-10-19", "2026-10-25"))

	exec(t, db, `INSERT INTO school_holidays (school_id, name, start_date, end_date, created_by) VALUES
		(?, 'Libur satu hari', '2026-10-21', '2026-10-21', ?), (?, 'Libur rentang', '2026-10-22', '2026-10-23', ?)`,
		w.school, w.admin, w.school, w.admin)
	assert.Equal(t, []string{"2026-10-19", "2026-10-20"}, days(t, repo, w, "2026-10-19", "2026-10-25"))

	// Jeda antar semester (20 Des – 3 Jan) bukan hari sekolah; semester mengikuti tanggal.
	rows, err := repo.SchoolDays(context.Background(), w.school, d("2026-12-18"), d("2027-01-05"))
	require.NoError(t, err)
	require.Len(t, rows, 3)
	assert.Equal(t, "2026-12-18", rows[0].Date.String())
	assert.Equal(t, w.sem1, rows[0].SemesterID)
	assert.Equal(t, "2027-01-04", rows[1].Date.String())
	assert.Equal(t, w.sem2, rows[1].SemesterID)

	// Enam hari kerja: Sabtu ikut.
	set.WorkDays = attendance.WorkDays{1, 2, 3, 4, 5, 6}
	require.NoError(t, repo.UpdateSettings(context.Background(), set))
	assert.Contains(t, days(t, repo, w, "2026-10-24", "2026-10-25"), "2026-10-24")
}

func TestCheckInQuery(t *testing.T) {
	db := openDB(t)
	w := newWorld(t, db, "Asia/Makassar")
	repo := attendance.NewRepository(db)
	ctx := context.Background()
	at := time.Date(2026, 10, 19, 6, 41, 10, 0, time.UTC)
	ip := "203.0.113.7"
	row := attendance.CheckInRow{SchoolID: w.school, StudentID: w.s1, SemesterID: w.sem1, ClassID: w.class,
		Date: d("2026-10-19"), Status: attendance.StatusPresent, CheckedInAt: at, IP: &ip}

	rec, err := repo.CheckIn(ctx, row)
	require.NoError(t, err)
	require.NotNil(t, rec)
	assert.True(t, rec.CheckedInAt.Equal(at), "checked_in_at dari parameter (Clock)")
	require.NotNil(t, rec.IPAddress)
	assert.Equal(t, ip, *rec.IPAddress, "pemetaan inet")

	row.Status = attendance.StatusLate
	again, err := repo.CheckIn(ctx, row)
	require.NoError(t, err)
	assert.Nil(t, again, "panggilan kedua tidak mengubah apa pun")
	cur, _ := repo.Record(ctx, w.s1, d("2026-10-19"))
	assert.Equal(t, attendance.StatusPresent, cur.Status)

	// Baris izin ditimpa presensi selfie.
	lr := insertLeave(t, db, w, w.s2, "sick", "2026-10-19", "2026-10-19", "approved")
	exec(t, db, `INSERT INTO attendance_records (school_id, student_id, attendance_date, semester_id, class_id, status, source, leave_request_id)
		VALUES (?, ?, '2026-10-19', ?, ?, 'sick', 'leave', ?)`, w.school, w.s2, w.sem1, w.class, lr)
	row.StudentID = w.s2
	rec, err = repo.CheckIn(ctx, row)
	require.NoError(t, err)
	require.NotNil(t, rec)
	assert.Equal(t, attendance.SourceSelfie, rec.Source)
	assert.Nil(t, rec.LeaveRequestID)
}

func insertLeave(t *testing.T, db *gorm.DB, w *world, student uuid.UUID, typ, from, to, status string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	var decided any
	if status == "approved" {
		decided = w.admin
	}
	exec(t, db, `INSERT INTO leave_requests (id, school_id, student_id, leave_type, start_date, end_date, reason, status, decided_by, decided_at)
		VALUES (?, ?, ?, ?, ?, ?, 'uji', ?, ?, CASE WHEN ? THEN now() END)`,
		id, w.school, student, typ, from, to, status, decided, status == "approved")
	return id
}

func TestApplyAndRevokeLeave(t *testing.T) {
	db := openDB(t)
	w := newWorld(t, db, "Asia/Jakarta")
	repo := attendance.NewRepository(db)
	ctx := context.Background()

	// Senin hadir, Selasa alpa (hari sudah ditutup), Rabu belum ada baris.
	exec(t, db, `INSERT INTO attendance_records (school_id, student_id, attendance_date, semester_id, class_id, status, source, checked_in_at)
		VALUES (?, ?, '2026-10-19', ?, ?, 'present', 'selfie', now())`, w.school, w.s1, w.sem1, w.class)
	exec(t, db, `INSERT INTO attendance_records (school_id, student_id, attendance_date, semester_id, class_id, status, source)
		VALUES (?, ?, '2026-10-20', ?, ?, 'absent', 'system')`, w.school, w.s1, w.sem1, w.class)
	exec(t, db, `INSERT INTO attendance_day_closures (school_id, attendance_date) VALUES (?, '2026-10-20')`, w.school)

	lr := insertLeave(t, db, w, w.s1, "permission", "2026-10-19", "2026-10-25", "approved")
	in := attendance.ApplyLeaveInput{SchoolID: w.school, LeaveID: lr, StudentID: w.s1, LeaveType: "permission",
		StartDate: d("2026-10-19"), EndDate: d("2026-10-25"), ActorID: w.admin}
	res, err := repo.ApplyLeave(ctx, in, attendance.StatusExcused)
	require.NoError(t, err)
	// Selasa diubah dari alpa, Rabu–Jumat dibuat baru; Senin (hadir) dan akhir pekan tidak.
	require.Len(t, res, 4)
	assert.Equal(t, "2026-10-20", res[0].AttendanceDate.String())
	assert.False(t, res[0].Inserted)
	require.NotNil(t, res[0].OldStatus)
	assert.Equal(t, "absent", *res[0].OldStatus)
	assert.True(t, res[1].Inserted)
	mon, _ := repo.Record(ctx, w.s1, d("2026-10-19"))
	assert.Equal(t, "present", mon.Status, "hari hadir tidak ditimpa izin")

	// Siswa tanpa kelas: tidak ada baris yang dibuat.
	lr2 := insertLeave(t, db, w, w.noClass, "sick", "2026-10-19", "2026-10-20", "approved")
	res2, err := repo.ApplyLeave(ctx, attendance.ApplyLeaveInput{SchoolID: w.school, LeaveID: lr2, StudentID: w.noClass,
		StartDate: d("2026-10-19"), EndDate: d("2026-10-20")}, attendance.StatusSick)
	require.NoError(t, err)
	assert.Empty(t, res2)

	// Constraint ar_leave_link_check: source leave wajib punya leave_request_id.
	err = db.Exec(`UPDATE attendance_records SET leave_request_id = NULL WHERE student_id = ? AND attendance_date = '2026-10-21'`, w.s1).Error
	assert.True(t, errors.Is(err, gorm.ErrCheckConstraintViolated), "ar_leave_link_check: %v", err)

	// Pembatalan: Selasa (sudah ditutup) menjadi alpa, Rabu–Jumat (belum ditutup) dihapus.
	revoked, err := repo.RevokeLeave(ctx, lr)
	require.NoError(t, err)
	require.Len(t, revoked, 4)
	assert.True(t, revoked[0].Closed)
	tue, err := repo.Record(ctx, w.s1, d("2026-10-20"))
	require.NoError(t, err)
	assert.Equal(t, "absent", tue.Status)
	assert.Equal(t, "system", tue.Source)
	_, err = repo.Record(ctx, w.s1, d("2026-10-21"))
	assert.ErrorIs(t, err, attendance.ErrNotFound)
}

func TestCloseDayJob(t *testing.T) {
	db := openDB(t)
	wib := newWorld(t, db, "Asia/Jakarta")
	wita := newWorld(t, db, "Asia/Makassar")
	repo := attendance.NewRepository(db)
	ctx := context.Background()

	// Senin 19 Okt 09:06 WITA = 08:06 WIB = 01:06 UTC. Jam tutup 09:00 + jeda 5 menit.
	now := time.Date(2026, 10, 19, 1, 6, 0, 0, time.UTC)
	targets, err := repo.CloseTargets(ctx, now, 5*time.Minute)
	require.NoError(t, err)
	byschool := map[uuid.UUID][]string{}
	for _, t := range targets {
		byschool[t.SchoolID] = append(byschool[t.SchoolID], t.AttendanceDate.String())
	}
	assert.Contains(t, byschool[wita.school], "2026-10-19", "WITA sudah lewat jam tutup")
	assert.NotContains(t, byschool[wib.school], "2026-10-19", "WIB belum lewat jam tutup")
	assert.Contains(t, byschool[wib.school], "2026-10-16", "susulan hari yang terlewat")
	assert.Len(t, byschool[wib.school], 10, "14 hari ke belakang = 10 hari sekolah")
	assert.NotContains(t, byschool[wib.school], "2026-10-17", "akhir pekan tidak ditutup")

	// s1 hadir, s2 punya izin, noClass tanpa kelas, out sudah tidak aktif → alpa hanya untuk tidak ada.
	exec(t, db, `INSERT INTO attendance_records (school_id, student_id, attendance_date, semester_id, class_id, status, source, checked_in_at)
		VALUES (?, ?, '2026-10-19', ?, ?, 'present', 'selfie', now())`, wita.school, wita.s1, wita.sem1, wita.class)
	n, closed, err := repo.CloseDay(ctx, wita.school, d("2026-10-19"))
	require.NoError(t, err)
	assert.True(t, closed)
	assert.Equal(t, 1, n, "hanya s2 (aktif, berkelas, tanpa presensi)")
	rec, err := repo.Record(ctx, wita.s2, d("2026-10-19"))
	require.NoError(t, err)
	assert.Equal(t, "absent", rec.Status)
	_, err = repo.Record(ctx, wita.noClass, d("2026-10-19"))
	assert.ErrorIs(t, err, attendance.ErrNotFound, "siswa tanpa kelas tidak dibuatkan alpa")
	_, err = repo.Record(ctx, wita.out, d("2026-10-19"))
	assert.ErrorIs(t, err, attendance.ErrNotFound, "siswa nonaktif tidak dibuatkan alpa")

	n, closed, err = repo.CloseDay(ctx, wita.school, d("2026-10-19"))
	require.NoError(t, err)
	assert.False(t, closed, "idempoten")
	assert.Zero(t, n)
	var gen int
	require.NoError(t, db.Raw(`SELECT absent_generated FROM attendance_day_closures WHERE school_id = ? AND attendance_date = '2026-10-19'`,
		wita.school).Scan(&gen).Error)
	assert.Equal(t, 1, gen)

	// Satu baris per siswa per hari (primary key).
	err = db.Exec(`INSERT INTO attendance_records (school_id, student_id, attendance_date, semester_id, class_id, status, source)
		VALUES (?, ?, '2026-10-19', ?, ?, 'absent', 'system')`, wita.school, wita.s2, wita.sem1, wita.class).Error
	assert.True(t, errors.Is(err, gorm.ErrDuplicatedKey))
}

func TestReports(t *testing.T) {
	db := openDB(t)
	w := newWorld(t, db, "Asia/Jakarta")
	repo := attendance.NewRepository(db)
	ctx := context.Background()
	add := func(student uuid.UUID, day, status, source string, leaveID *uuid.UUID) {
		exec(t, db, `INSERT INTO attendance_records (school_id, student_id, attendance_date, semester_id, class_id, status, source, checked_in_at, late_minutes, leave_request_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, CASE WHEN ? = 'selfie' THEN now() END, CASE WHEN ? = 'late' THEN 5 END, ?)`,
			w.school, student, day, w.sem1, w.class, status, source, source, status, leaveID)
	}
	lr := insertLeave(t, db, w, w.s1, "sick", "2026-10-07", "2026-10-07", "approved")
	add(w.s1, "2026-10-05", "present", "selfie", nil)
	add(w.s1, "2026-10-06", "late", "selfie", nil)
	add(w.s1, "2026-10-07", "sick", "leave", &lr)
	add(w.s1, "2026-10-08", "excused", "admin", nil)
	add(w.s1, "2026-10-09", "absent", "system", nil)
	// 12 Okt tanpa baris (lewat → alpa); 13 Okt "hari ini" tanpa baris.

	rows, err := repo.Monthly(ctx, w.school, w.s1, d("2026-10-01"), d("2026-10-31"))
	require.NoError(t, err)
	assert.Len(t, rows, 22, "Oktober 2026: 22 hari sekolah")
	assert.Equal(t, "2026-10-01", rows[0].Date.String())
	assert.Nil(t, rows[0].Status)

	report, err := repo.ClassReport(ctx, w.school, w.sem1, w.class, d("2026-10-05"), d("2026-10-31"), d("2026-10-13"))
	require.NoError(t, err)
	require.Len(t, report, 2, "dua siswa aktif berkelas")
	var s1 attendance.ClassReportRow
	for _, r := range report {
		if r.StudentID == w.s1 {
			s1 = r
		}
	}
	// Hari dihitung: 5–9 dan 12 Okt (sebelum "hari ini" 13 Okt) = 6.
	assert.Equal(t, 6, s1.SchoolDays)
	assert.Equal(t, attendance.ClassReportRow{StudentID: w.s1, NIS: "N1", Name: s1.Name, Present: 1, Late: 1, Excused: 1, Sick: 1,
		Absent: 2, SchoolDays: 6}, s1)
}

func TestLeaveConstraintsAndIsolation(t *testing.T) {
	db := openDB(t)
	a := newWorld(t, db, "Asia/Jakarta")
	b := newWorld(t, db, "Asia/Jakarta")
	repo := leave.NewRepository(db)
	ctx := context.Background()
	mk := func(from, to string) *leave.Request {
		return &leave.Request{SchoolID: a.school, StudentID: a.s1, LeaveType: "sick", StartDate: d(from), EndDate: d(to),
			Reason: "uji", Status: leave.StatusPending, SubmittedAt: time.Now()}
	}
	first := mk("2026-10-20", "2026-10-22")
	require.NoError(t, repo.Create(ctx, first, nil))
	assert.ErrorIs(t, repo.Create(ctx, mk("2026-10-22", "2026-10-23"), nil), leave.ErrOverlap, "ex_lr_no_overlap (23P01)")
	require.NoError(t, repo.Create(ctx, mk("2026-10-23", "2026-10-23"), nil), "tidak beririsan")

	ok, err := repo.Cancel(ctx, a.school, first.ID, a.admin, leave.StatusPending, nil, time.Now())
	require.NoError(t, err)
	assert.True(t, ok)
	require.NoError(t, repo.Create(ctx, mk("2026-10-21", "2026-10-21"), nil), "izin dibatalkan tidak menghalangi")

	_, err = repo.Find(ctx, b.school, first.ID)
	assert.ErrorIs(t, err, leave.ErrNotFound, "sekolah lain tidak melihat izin")
	approved, err := repo.Approve(ctx, b.school, first.ID, b.admin, nil, time.Now())
	require.NoError(t, err)
	assert.Nil(t, approved, "sekolah lain tidak dapat memutuskan")
}
