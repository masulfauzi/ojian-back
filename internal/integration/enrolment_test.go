//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/modules/attendance"
	"github.com/masulfauzi/ojian-back/internal/modules/journal"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// closeAll menjalankan penutupan hari untuk satu sekolah pada waktu now (tanpa menyentuh sekolah uji
// lain) dan mengembalikan tanggal yang ditutup.
func closeAll(t *testing.T, repo attendance.Repository, school uuid.UUID, now time.Time) []string {
	t.Helper()
	targets, err := repo.CloseTargets(context.Background(), now, 5*time.Minute)
	require.NoError(t, err)
	out := []string{}
	for _, tg := range targets {
		if tg.SchoolID != school {
			continue
		}
		_, closed, err := repo.CloseDay(context.Background(), school, tg.AttendanceDate)
		require.NoError(t, err)
		require.True(t, closed)
		out = append(out, tg.AttendanceDate.String())
	}
	return out
}

func absences(t *testing.T, db *gorm.DB, student uuid.UUID) []string {
	t.Helper()
	out := []string{}
	require.NoError(t, db.Raw(`SELECT attendance_date::text FROM attendance_records
		WHERE student_id = ? AND status = 'absent' AND source = 'system' ORDER BY attendance_date`, student).Scan(&out).Error)
	return out
}

// TestCloseDaysFromRegistration: hari sebelum dan pada tanggal pendaftaran (zona waktu sekolah) tidak
// pernah ditutup; hari sesudahnya ditutup seperti biasa.
func TestCloseDaysFromRegistration(t *testing.T) {
	db := openDB(t)
	repo := attendance.NewRepository(db)
	// Jumat 18 Des 2026 12:00 WIB / 14:00 WIT, semua jendela presensi sudah ditutup.
	now := time.Date(2026, 12, 18, 5, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		tz, registered string
		want           []string
	}{
		"WIB siang":                    {"Asia/Jakarta", "2026-12-15T05:00:00Z", []string{"2026-12-16", "2026-12-17", "2026-12-18"}},
		"WIB 23:59:59 tanggal 15":      {"Asia/Jakarta", "2026-12-15T16:59:59Z", []string{"2026-12-16", "2026-12-17", "2026-12-18"}},
		"WIB 00:00 tanggal 16":         {"Asia/Jakarta", "2026-12-15T17:00:00Z", []string{"2026-12-17", "2026-12-18"}},
		"WIT 23:59:59 tanggal 15":      {"Asia/Jayapura", "2026-12-15T14:59:59Z", []string{"2026-12-16", "2026-12-17", "2026-12-18"}},
		"WIT 00:00 tanggal 16":         {"Asia/Jayapura", "2026-12-15T15:00:00Z", []string{"2026-12-17", "2026-12-18"}},
		"mendaftar hari ini":           {"Asia/Jakarta", "2026-12-18T04:00:00Z", []string{}},
		"sekolah lama susulan 14 hari": {"Asia/Jakarta", "2026-07-01T01:00:00Z", []string{"2026-12-04", "2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11", "2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, db, tc.tz)
			w.registeredAt(t, tc.registered)
			assert.Equal(t, tc.want, closeAll(t, repo, w.school, now))
			assert.Equal(t, tc.want, absences(t, db, w.s1))
			assert.Empty(t, closeAll(t, repo, w.school, now), "idempoten")
		})
	}
}

// TestNoAbsenceBeforeEnrolment: di sekolah lama, siswa yang ditambahkan atau masuk kelas belakangan
// tidak dibuatkan alpa untuk hari sebelumnya, dan rekap (siswa, kelas, jurnal) tidak menurunkannya.
func TestNoAbsenceBeforeEnrolment(t *testing.T) {
	db := openDB(t)
	tw := newTeachWorld(t, db)
	w := tw.world
	repo := attendance.NewRepository(db)
	ctx := context.Background()
	// s2 didata Rabu 14 Okt 23:30 WIB (16:30 UTC); s1 siswa lama.
	exec(t, db, `UPDATE students SET created_at = '2026-10-14T16:30:00Z' WHERE id = ?`, w.s2)
	exec(t, db, `UPDATE class_students SET created_at = '2026-10-14T16:30:00Z' WHERE student_id = ?`, w.s2)
	// noClass adalah siswa lama yang baru masuk kelas Kamis 15 Okt 00:30 WIB.
	exec(t, db, `INSERT INTO class_students (student_id, semester_id, class_id, school_id, academic_year_id, created_at)
		VALUES (?, ?, ?, ?, ?, '2026-10-14T17:30:00Z')`, w.noClass, w.sem1, w.class, w.school, w.year)
	// s2 tetap presensi pada hari didata: dihitung hadir.
	exec(t, db, `INSERT INTO attendance_records (school_id, student_id, attendance_date, semester_id, class_id, status, source, checked_in_at)
		VALUES (?, ?, '2026-10-14', ?, ?, 'present', 'selfie', now())`, w.school, w.s2, w.sem1, w.class)

	// Job sempat mati; susulan dijalankan Sabtu 17 Okt.
	closed := closeAll(t, repo, w.school, time.Date(2026, 10, 17, 5, 0, 0, 0, time.UTC))
	assert.Len(t, closed, 10)
	assert.Len(t, absences(t, db, w.s1), 10)
	assert.Equal(t, []string{"2026-10-15", "2026-10-16"}, absences(t, db, w.s2))
	assert.Equal(t, []string{"2026-10-16"}, absences(t, db, w.noClass))

	// Rekap kelas Senin 12 – Jumat 16 Okt.
	report, err := repo.ClassReport(ctx, w.school, w.sem1, w.class, d("2026-10-12"), d("2026-10-16"), d("2026-10-17"))
	require.NoError(t, err)
	got := map[uuid.UUID][3]int{}
	for _, r := range report {
		got[r.StudentID] = [3]int{r.Present, r.Absent, r.SchoolDays}
	}
	assert.Equal(t, map[uuid.UUID][3]int{w.s1: {0, 5, 5}, w.s2: {1, 2, 3}, w.noClass: {0, 1, 1}}, got)

	// Rekap bulanan siswa lewat service.
	var user uuid.UUID
	require.NoError(t, db.Raw(`SELECT user_id FROM students WHERE id = ?`, w.s2).Row().Scan(&user))
	clk := clock.NewFake(time.Date(2026, 10, 17, 5, 0, 0, 0, time.UTC))
	month, err := attendance.NewService(repo, nil, nil, nil, clk).Monthly(ctx, identity.Identity{UserID: user, SchoolID: &w.school}, "2026-10")
	require.NoError(t, err)
	assert.Equal(t, attendance.MonthlySummary{SchoolDays: 3, Present: 1, Absent: 2, AttendancePercent: 33.3}, month.Summary)
	assert.Len(t, month.Days, 3)

	// Jurnal Selasa 13 Okt: hanya s1 yang alpa, dua siswa baru tanpa status.
	j := tw.journal(tw.t1, w.class, "2026-10-13", 1, 2)
	require.NoError(t, journal.NewRepository(db).Create(ctx, j))
	counts, err := journal.NewRepository(db).Attendance(ctx, []uuid.UUID{j.ID}, d("2026-10-17"))
	require.NoError(t, err)
	assert.Equal(t, journal.AttendanceCount{JournalID: j.ID, Total: 3, Absent: 1, NotYet: 2}, counts[j.ID])
	teacher := identity.Identity{UserID: tw.t1, RoleID: uuid.New(), SchoolID: &w.school, RoleCode: identity.RoleTeacher}
	st, err := journalService(db, clk, 100, uuid.New()).Students(ctx, teacher, nil, j.ID)
	require.NoError(t, err)
	assert.Equal(t, journal.AttendanceSummary{Total: 3, Absent: 1, NotYet: 2}, st.Summary, "sama dengan ringkasan daftar jurnal")
}
