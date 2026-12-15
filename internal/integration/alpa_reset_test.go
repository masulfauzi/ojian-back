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

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/modules/attendance"
	"github.com/masulfauzi/ojian-back/internal/modules/classroom"
	"github.com/masulfauzi/ojian-back/internal/modules/leave"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// resetWorld: sekolah lama; s1 siswa lama, s2 didata dan masuk kelas Rabu 14 Okt 23:30 WIB sehingga
// wajib presensi mulai Kamis 15 Okt. Hari 12–16 Okt sudah ditutup, "sekarang" Sabtu 17 Okt.
type resetWorld struct {
	*world
	t     *testing.T
	repo  attendance.Repository
	svc   *attendance.Service
	actor identity.Identity
}

func newResetWorld(t *testing.T, db *gorm.DB) *resetWorld {
	t.Helper()
	w := newWorld(t, db, "Asia/Jakarta")
	exec(t, db, `UPDATE students SET created_at = '2026-10-14T16:30:00Z' WHERE id = ?`, w.s2)
	exec(t, db, `UPDATE class_students SET created_at = '2026-10-14T16:30:00Z' WHERE student_id = ?`, w.s2)
	repo := attendance.NewRepository(db)
	for _, day := range []string{"2026-10-12", "2026-10-13", "2026-10-14", "2026-10-15", "2026-10-16"} {
		_, closed, err := repo.CloseDay(context.Background(), w.school, d(day))
		require.NoError(t, err)
		require.True(t, closed)
	}
	// Baris alpa ditulis saat hari itu ditutup (09:05 WIB), bukan pada waktu test berjalan.
	exec(t, db, `UPDATE attendance_records SET created_at = attendance_date + time '02:05' WHERE school_id = ?`, w.school)
	return &resetWorld{world: w, t: t, repo: repo,
		svc: attendance.NewService(repo, nil, nil, database.NewTransactor(db),
			clock.NewFake(time.Date(2026, 10, 17, 5, 0, 0, 0, time.UTC))),
		actor: identity.Identity{UserID: w.admin, SchoolID: &w.school}}
}

// manual menyimpan presensi manual; baris baru dianggap ditulis pada 17 Okt.
func (w *resetWorld) manual(student uuid.UUID, day string) {
	w.t.Helper()
	require.NoError(w.t, w.repo.SaveManual(context.Background(), &attendance.Record{SchoolID: w.school, StudentID: student,
		AttendanceDate: d(day), SemesterID: w.sem1, ClassID: w.class, Status: attendance.StatusPresent}))
	w.backdateNew()
}

func (w *resetWorld) backdateNew() {
	w.t.Helper()
	exec(w.t, w.db, `UPDATE attendance_records SET created_at = '2026-10-17T04:00:00Z'
		WHERE school_id = ? AND created_at > '2026-10-17T04:00:00Z'`, w.school)
}

func (w *resetWorld) leave(student uuid.UUID, from, to string) uuid.UUID {
	w.t.Helper()
	id := insertLeave(w.t, w.db, w.world, student, "sick", from, to, "approved")
	_, err := w.svc.ApplyLeave(context.Background(), attendance.ApplyLeaveInput{SchoolID: w.school, LeaveID: id,
		StudentID: student, LeaveType: "sick", StartDate: d(from), EndDate: d(to), ActorID: w.admin})
	require.NoError(w.t, err)
	w.backdateNew()
	return id
}

func (w *resetWorld) revoke(student, leaveID uuid.UUID) int {
	w.t.Helper()
	note := "uji"
	ok, err := leave.NewRepository(w.db).Cancel(context.Background(), w.school, leaveID, w.admin, leave.StatusApproved, &note, time.Now())
	require.NoError(w.t, err)
	require.True(w.t, ok)
	n, err := w.svc.RevokeLeave(context.Background(), attendance.RevokeLeaveInput{SchoolID: w.school, LeaveID: leaveID,
		StudentID: student, ActorID: w.admin, Reason: "uji"})
	require.NoError(w.t, err)
	return n
}

func (w *resetWorld) remove(student uuid.UUID, day string) {
	w.t.Helper()
	require.NoError(w.t, w.svc.Delete(context.Background(), w.actor, nil, student, day, attendance.DeleteRequest{Reason: "uji"}))
}

// rows: tanggal → "status/source" seluruh baris presensi siswa.
func (w *resetWorld) rows(student uuid.UUID) map[string]string {
	w.t.Helper()
	var rs []struct{ Day, Val string }
	require.NoError(w.t, w.db.Raw(`SELECT attendance_date::text AS day, status || '/' || source AS val
		FROM attendance_records WHERE student_id = ?`, student).Scan(&rs).Error)
	out := map[string]string{}
	for _, r := range rs {
		out[r.Day] = r.Val
	}
	return out
}

// lastStatus: new_status terakhir di riwayat per tanggal ("-" = baris dihapus).
func (w *resetWorld) lastStatus(student uuid.UUID) map[string]string {
	w.t.Helper()
	var rs []struct{ Day, Val string }
	require.NoError(w.t, w.db.Raw(`SELECT DISTINCT ON (attendance_date) attendance_date::text AS day,
		COALESCE(new_status, '-') AS val FROM attendance_record_logs WHERE student_id = ?
		ORDER BY attendance_date, id DESC`, student).Scan(&rs).Error)
	out := map[string]string{}
	for _, r := range rs {
		out[r.Day] = r.Val
	}
	return out
}

// TestDeleteManualBeforeRequired: menghapus presensi manual pada hari yang sudah ditutup hanya
// menyisakan alpa bila siswa sudah wajib presensi hari itu.
func TestDeleteManualBeforeRequired(t *testing.T) {
	w := newResetWorld(t, openDB(t))
	for _, day := range []string{"2026-10-13", "2026-10-14", "2026-10-15"} {
		w.manual(w.s2, day)
		w.remove(w.s2, day)
	}
	assert.Equal(t, map[string]string{"2026-10-15": "absent/system", "2026-10-16": "absent/system"}, w.rows(w.s2))
	assert.Equal(t, map[string]string{"2026-10-13": "-", "2026-10-14": "-", "2026-10-15": "absent"}, w.lastStatus(w.s2))

	w.manual(w.s1, "2026-10-13")
	w.remove(w.s1, "2026-10-13")
	assert.Equal(t, "absent/system", w.rows(w.s1)["2026-10-13"], "siswa lama tetap alpa")
}

// TestRevokeLeaveBeforeRequired: pembatalan izin yang melintasi tanggal wajib presensi.
func TestRevokeLeaveBeforeRequired(t *testing.T) {
	w := newResetWorld(t, openDB(t))
	id := w.leave(w.s2, "2026-10-13", "2026-10-19") // Senin 19 belum ditutup
	require.Len(t, w.rows(w.s2), 5)
	assert.Equal(t, 5, w.revoke(w.s2, id))
	assert.Equal(t, map[string]string{"2026-10-15": "absent/system", "2026-10-16": "absent/system"}, w.rows(w.s2))
	assert.Equal(t, map[string]string{"2026-10-13": "-", "2026-10-14": "-", "2026-10-15": "absent",
		"2026-10-16": "absent", "2026-10-19": "-"}, w.lastStatus(w.s2))

	id = w.leave(w.s1, "2026-10-13", "2026-10-14")
	w.revoke(w.s1, id)
	assert.Len(t, w.rows(w.s1), 5)
	assert.Equal(t, "absent/system", w.rows(w.s1)["2026-10-13"], "siswa lama tetap alpa")
}

// TestMoveClassKeepsEnrolment: pindah kelas langsung mempertahankan created_at keanggotaan, jadi
// tanggal wajib presensi dan alpa sebelumnya tidak berubah.
func TestMoveClassKeepsEnrolment(t *testing.T) {
	db := openDB(t)
	w := newResetWorld(t, db)
	other := uuid.New()
	exec(t, db, `INSERT INTO classes (id, school_id, academic_year_id, name, grade_level) VALUES (?, ?, ?, 'X-2', 10)`, other, w.school, w.year)
	require.NoError(t, classroom.NewRepository(db).UpsertMemberships(context.Background(), []classroom.ClassStudent{
		{StudentID: w.s1, SemesterID: w.sem1, ClassID: other, SchoolID: w.school, AcademicYearID: w.year}}))
	var kept bool
	require.NoError(t, db.Raw(`SELECT class_id = ? AND created_at = '2026-07-01T01:00:00Z' FROM class_students
		WHERE student_id = ? AND semester_id = ?`, other, w.s1, w.sem1).Row().Scan(&kept))
	assert.True(t, kept)
}

// TestRemoveAndReaddKeepsAbsence: siswa dikeluarkan lalu dimasukkan lagi (created_at keanggotaan
// menjadi baru). Alpa sebelum itu tetap alpa setelah koreksi/izin dibatalkan, tetapi hari yang
// barisnya baru ditulis sesudah masuk lagi tidak menjadi alpa.
func TestRemoveAndReaddKeepsAbsence(t *testing.T) {
	db := openDB(t)
	w := newResetWorld(t, db)
	ctx := context.Background()
	classes := classroom.NewRepository(db)
	// Senin 12 dan Selasa 13 ditutup selama s1 masih anggota; Rabu 14 siswa di luar kelas (tanpa baris).
	exec(t, db, `DELETE FROM attendance_records WHERE student_id = ? AND attendance_date = '2026-10-14'`, w.s1)
	require.NoError(t, classes.RemoveMembership(ctx, w.school, w.class, w.s1, w.sem1))
	require.NoError(t, classes.UpsertMemberships(ctx, []classroom.ClassStudent{
		{StudentID: w.s1, SemesterID: w.sem1, ClassID: w.class, SchoolID: w.school, AcademicYearID: w.year}}))
	exec(t, db, `UPDATE class_students SET created_at = '2026-10-17T01:00:00Z' WHERE student_id = ? AND semester_id = ?`, w.s1, w.sem1)

	w.manual(w.s1, "2026-10-13")
	w.remove(w.s1, "2026-10-13")
	id := w.leave(w.s1, "2026-10-14", "2026-10-16")
	w.revoke(w.s1, id)
	want := map[string]string{"2026-10-12": "absent/system", "2026-10-13": "absent/system",
		"2026-10-15": "absent/system", "2026-10-16": "absent/system"}
	assert.Equal(t, want, w.rows(w.s1))

	report, err := w.repo.ClassReport(ctx, w.school, w.sem1, w.class, d("2026-10-12"), d("2026-10-16"), d("2026-10-17"))
	require.NoError(t, err)
	for _, r := range report {
		if r.StudentID == w.s1 {
			assert.Equal(t, [2]int{4, 4}, [2]int{r.Absent, r.SchoolDays}, "rekap: alpa lama tetap, hari di luar kelas tidak dihitung")
		}
	}

	// Dikeluarkan tanpa dimasukkan lagi: pembatalan izin tetap mengembalikan alpa lama.
	id = w.leave(w.s1, "2026-10-15", "2026-10-15")
	require.NoError(t, classes.RemoveMembership(ctx, w.school, w.class, w.s1, w.sem1))
	w.revoke(w.s1, id)
	assert.Equal(t, want, w.rows(w.s1))
}
