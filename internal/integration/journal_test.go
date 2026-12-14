//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/modules/journal"
	"github.com/masulfauzi/ojian-back/internal/modules/teachingschedule"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type allowSubjects struct{}

func (allowSubjects) IsUsable(context.Context, uuid.UUID, uuid.UUID) (bool, error) { return true, nil }

type perms map[uuid.UUID]bool

func (p perms) HasPermission(_ context.Context, roleID uuid.UUID, _, _ string) (bool, error) {
	return p[roleID], nil
}

// teachWorld menambah dua guru (role teacher), satu mapel, dan kelas di tahun pelajaran lain.
type teachWorld struct {
	*world
	t1, t2, subject, otherYearClass uuid.UUID
}

func newTeachWorld(t *testing.T, db *gorm.DB) *teachWorld {
	w := &teachWorld{world: newWorld(t, db, "Asia/Jakarta"), t1: uuid.New(), t2: uuid.New(), subject: uuid.New(), otherYearClass: uuid.New()}
	for i, id := range []uuid.UUID{w.t1, w.t2} {
		exec(t, db, `INSERT INTO users (id, school_id, name, username, password_hash) VALUES (?, ?, ?, ?, 'x')`,
			id, w.school, []string{"Bu Sari", "Pak Budi"}[i], "guru"+id.String()[:8])
		exec(t, db, `INSERT INTO user_roles (user_id, role_id, is_default)
			SELECT ?, id, true FROM roles WHERE code = 'teacher' AND school_id IS NULL`, id)
	}
	exec(t, db, `UPDATE semesters SET is_active = true WHERE id = ?`, w.sem1)
	exec(t, db, `INSERT INTO subjects (id, school_id, code, name) VALUES (?, ?, 'BD', 'Basis Data')`, w.subject, w.school)
	year2 := uuid.New()
	exec(t, db, `INSERT INTO academic_years (id, school_id, name, start_date, end_date) VALUES (?, ?, '2027/2028', '2027-07-12', '2028-06-30')`,
		year2, w.school)
	exec(t, db, `INSERT INTO classes (id, school_id, academic_year_id, name, grade_level) VALUES (?, ?, ?, 'XII-1', 12)`,
		w.otherYearClass, w.school, year2)
	return w
}

func (w *teachWorld) journal(teacher uuid.UUID, class uuid.UUID, day string, from, to int16) *journal.Journal {
	return &journal.Journal{SchoolID: w.school, SemesterID: w.sem1, AcademicYearID: w.year, TeacherID: teacher, ClassID: class,
		SubjectID: w.subject, JournalDate: d(day), PeriodFrom: from, PeriodTo: to, Topic: "Materi uji", CreatedBy: teacher}
}

func TestJournalConstraints(t *testing.T) {
	db := openDB(t)
	w := newTeachWorld(t, db)
	repo := journal.NewRepository(db)
	ctx := context.Background()

	require.NoError(t, repo.Create(ctx, w.journal(w.t1, w.class, "2026-10-19", 1, 2)))
	assert.ErrorIs(t, repo.Create(ctx, w.journal(w.t1, w.class, "2026-10-19", 2, 3)), journal.ErrOverlap, "ex_tj_teacher_no_overlap (23P01)")
	require.NoError(t, repo.Create(ctx, w.journal(w.t2, w.class, "2026-10-19", 1, 2)), "dua guru di kelas yang sama pada jam yang sama boleh")
	assert.ErrorIs(t, repo.Create(ctx, w.journal(w.t1, w.class, "2026-12-21", 1, 1)), journal.ErrOutsideSemester, "trigger JR001")
	assert.ErrorIs(t, repo.Create(ctx, w.journal(w.t1, w.otherYearClass, "2026-10-20", 1, 1)), journal.ErrClassScope,
		"FK kelas lintas tahun pelajaran (23503)")

	// Kolom turunan day_of_week: Senin (19 Okt) sampai Minggu (25 Okt).
	for i, day := range []string{"2026-10-19", "2026-10-20", "2026-10-21", "2026-10-22", "2026-10-23", "2026-10-24", "2026-10-25"} {
		var dow int
		require.NoError(t, db.Raw(`SELECT extract(isodow FROM ?::date)::int`, day).Scan(&dow).Error)
		assert.Equal(t, i+1, dow)
	}
	rows, _, err := repo.List(ctx, journal.ListFilter{SchoolID: w.school, SemesterID: w.sem1, TeacherID: &w.t1, Limit: 10})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, int16(1), rows[0].DayOfWeek)

	// ex_ts_teacher_no_overlap.
	srepo := teachingschedule.NewRepository(db)
	slot := func(from, to int16) *teachingschedule.Schedule {
		return &teachingschedule.Schedule{SchoolID: w.school, SemesterID: w.sem1, AcademicYearID: w.year, TeacherID: w.t1,
			ClassID: w.class, SubjectID: w.subject, DayOfWeek: 1, PeriodFrom: from, PeriodTo: to, Source: "manual", CreatedBy: w.t1}
	}
	require.NoError(t, srepo.Create(ctx, slot(1, 2)))
	assert.ErrorIs(t, srepo.Create(ctx, slot(2, 4)), teachingschedule.ErrOverlap)
	other := slot(1, 2)
	other.TeacherID = w.t2
	require.NoError(t, srepo.Create(ctx, other), "guru lain pada jam yang sama boleh")

	// Isolasi: sekolah lain tidak menemukan jurnal.
	b := newWorld(t, db, "Asia/Jakarta")
	_, err = repo.Find(ctx, b.school, rows[0].ID)
	assert.ErrorIs(t, err, journal.ErrNotFound)
}

func journalService(db *gorm.DB, clk clock.Clock, maxRows int, adminRole uuid.UUID) *journal.Service {
	return journal.NewService(journal.NewRepository(db), allowSubjects{}, perms{adminRole: true}, clk, maxRows)
}

func TestJournalServiceStudentsAndExport(t *testing.T) {
	db := openDB(t)
	w := newTeachWorld(t, db)
	ctx := context.Background()
	loc, _ := time.LoadLocation("Asia/Jakarta")
	clk := clock.NewFake(time.Date(2026, 10, 19, 10, 0, 0, 0, loc)) // Senin
	adminRole := uuid.New()
	svc := journalService(db, clk, 50000, adminRole)
	teacher := identity.Identity{UserID: w.t1, RoleID: uuid.New(), SchoolID: &w.school, RoleCode: identity.RoleTeacher}
	teacher2 := identity.Identity{UserID: w.t2, RoleID: teacher.RoleID, SchoolID: &w.school, RoleCode: identity.RoleTeacher}
	admin := identity.Identity{UserID: w.admin, RoleID: adminRole, SchoolID: &w.school, RoleCode: identity.RoleSchoolAdmin}
	req := func(day string, from, to int16, topic string) journal.JournalRequest {
		return journal.JournalRequest{JournalDate: day, PeriodFrom: from, PeriodTo: to, ClassID: w.class, SubjectID: w.subject, Topic: topic}
	}

	// Aturan tanggal end to end.
	codes := map[string]string{"2026-10-20": "JOURNAL_DATE_FUTURE", "2026-10-18": "NOT_SCHOOL_DAY", "2026-10-02": "JOURNAL_DATE_TOO_OLD"}
	for day, want := range codes {
		_, err := svc.Create(ctx, teacher, "", "", req(day, 1, 2, "Materi"))
		ae, ok := apperror.As(err)
		require.True(t, ok, day)
		assert.Equal(t, want, string(ae.Code), day)
	}
	exec(t, db, `INSERT INTO school_holidays (school_id, name, start_date, end_date, created_by) VALUES (?, 'Libur', '2026-10-15', '2026-10-15', ?)`,
		w.school, w.admin)
	_, err := svc.Create(ctx, teacher, "", "", req("2026-10-15", 1, 2, "Materi"))
	assert.Equal(t, "NOT_SCHOOL_DAY", string(must(t, err).Code), "hari libur")
	_, err = svc.Create(ctx, teacher, w.sem2.String(), "", req("2026-10-14", 1, 2, "Materi"))
	assert.Equal(t, "JOURNAL_DATE_OUTSIDE_SEMESTER", string(must(t, err).Code), "semester dipilih berbeda dengan tanggal")

	past, err := svc.Create(ctx, teacher, "", "", req("2026-10-14", 1, 2, "=HYPERLINK(\"http://x\")"))
	require.NoError(t, err)
	today, err := svc.Create(ctx, teacher, "", "", req("2026-10-19", 3, 3, "Normalisasi tabel"))
	require.NoError(t, err)

	// Presensi pagi: s1 hadir pada 14 Okt, s2 tanpa baris (lampau → alpa); hari ini tanpa baris → null.
	exec(t, db, `INSERT INTO attendance_records (school_id, student_id, attendance_date, semester_id, class_id, status, source, checked_in_at,
		selfie_media_id, latitude, longitude, ip_address)
		VALUES (?, ?, '2026-10-14', ?, ?, 'present', 'selfie', now(), NULL, -6.2, 106.8, '10.0.0.1')`, w.school, w.s1, w.sem1, w.class)
	st, err := svc.Students(ctx, teacher, nil, past.ID)
	require.NoError(t, err)
	assert.Equal(t, journal.AttendanceSummary{Total: 2, Present: 1, Absent: 1}, st.Summary)
	raw, _ := json.Marshal(st)
	for _, banned := range []string{`"latitude"`, `"longitude"`, `"ip_address"`, `"selfie_media_id"`, `"user_agent"`, `"distance_m"`} {
		assert.NotContains(t, string(raw), banned, "tanpa data pribadi presensi")
	}
	st, err = svc.Students(ctx, admin, nil, today.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, st.Summary.NotYet, "hari ini tanpa baris = belum presensi")
	_, err = svc.Students(ctx, teacher2, nil, today.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound), "guru lain 404")
	_, err = svc.Update(ctx, teacher2, "", "", today.ID, req("2026-10-19", 3, 3, "x x x"))
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))

	sum, err := svc.Summary(ctx, teacher, "", "")
	require.NoError(t, err)
	assert.Equal(t, 2, sum.Meetings)
	assert.Equal(t, 3, sum.Periods)
	require.Len(t, sum.ByMonth, 1)
	assert.Equal(t, "2026-10", sum.ByMonth[0].Month)
	require.Len(t, sum.ByClasses, 1)

	// Ekspor dari database lalu dibuka kembali.
	file, err := svc.Export(ctx, teacher, journal.ExportQuery{IncludeAttendance: true}, true)
	require.NoError(t, err)
	x, err := excelize.OpenReader(bytes.NewReader(file.Data))
	require.NoError(t, err)
	defer x.Close()
	rows, _ := x.GetRows("Jurnal Mengajar")
	var found bool
	for _, r := range rows {
		for _, c := range r {
			if strings.HasPrefix(c, "=HYPERLINK") {
				found = true
			}
		}
	}
	assert.True(t, found, "materi diawali = tersimpan sebagai teks")
	for row := 9; row <= 10; row++ {
		f, _ := x.GetCellFormula("Jurnal Mengajar", "G"+itoaInt(row))
		assert.Empty(t, f)
	}

	small := journalService(db, clk, 1, adminRole)
	_, err = small.Export(ctx, teacher, journal.ExportQuery{}, true)
	assert.Equal(t, "EXPORT_TOO_LARGE", string(must(t, err).Code))
	all, err := svc.Export(ctx, admin, journal.ExportQuery{}, false)
	require.NoError(t, err)
	assert.Contains(t, all.Filename, "semua-guru")
}

func must(t *testing.T, err error) *apperror.Error {
	t.Helper()
	ae, ok := apperror.As(err)
	require.True(t, ok, "%v", err)
	return ae
}

func itoaInt(i int) string { return strconv.Itoa(i) }

func TestGenerateSchedule(t *testing.T) {
	db := openDB(t)
	w := newTeachWorld(t, db)
	ctx := context.Background()
	jrepo := journal.NewRepository(db)
	// Senin jam 1 dan jam 2 terpisah di tiga Senin (→ satu slot 1-2), Rabu jam 5 sekali (ambang).
	for _, day := range []string{"2026-09-28", "2026-10-05", "2026-10-12"} {
		require.NoError(t, jrepo.Create(ctx, w.journal(w.t1, w.class, day, 1, 1)))
		require.NoError(t, jrepo.Create(ctx, w.journal(w.t1, w.class, day, 2, 2)))
	}
	require.NoError(t, jrepo.Create(ctx, w.journal(w.t1, w.class, "2026-10-07", 5, 5)))
	for _, day := range []string{"2026-10-06", "2026-10-13"} {
		require.NoError(t, jrepo.Create(ctx, w.journal(w.t2, w.class, day, 3, 4)))
	}

	svc := teachingschedule.NewService(teachingschedule.NewRepository(db), allowSubjects{}, database.NewTransactor(db),
		clock.NewFake(time.Date(2026, 10, 19, 3, 0, 0, 0, time.UTC)))
	admin := identity.Identity{UserID: w.admin, SchoolID: &w.school, RoleCode: identity.RoleSchoolAdmin}
	t1 := identity.Identity{UserID: w.t1, SchoolID: &w.school, RoleCode: identity.RoleTeacher}

	pv, err := svc.Preview(ctx, admin, teachingschedule.GenerateRequest{}, false, "", "")
	require.NoError(t, err)
	assert.Len(t, pv.Accepted, 2)
	names := []string{pv.Accepted[0].TeacherName, pv.Accepted[1].TeacherName}
	assert.ElementsMatch(t, []string{"Bu Sari", "Pak Budi"}, names, "nama dari database")

	// Dua generate paralel tidak menghasilkan data ganda (advisory lock).
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.Generate(ctx, admin, teachingschedule.GenerateRequest{}, false, "", "")
		}(i)
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	var n int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM teaching_schedules WHERE school_id = ?`, w.school).Scan(&n).Error)
	assert.Equal(t, int64(2), n)

	list, err := svc.List(ctx, t1, teachingschedule.ListQuery{}, true)
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	assert.Equal(t, int16(1), list.Items[0].PeriodFrom)
	assert.Equal(t, int16(2), list.Items[0].PeriodTo)
	assert.Equal(t, 3, *list.Items[0].Occurrences)

	// Ubah menjadi manual 1-3, lalu generate ulang: slot manual tetap, tidak ada duplikat.
	three := int16(3)
	_, err = svc.Update(ctx, t1, nil, list.Items[0].ID, teachingschedule.UpdateSlotRequest{PeriodTo: &three}, true)
	require.NoError(t, err)
	g, err := svc.Generate(ctx, t1, teachingschedule.GenerateRequest{}, true, "", "")
	require.NoError(t, err)
	assert.Equal(t, 0, g.Created)
	assert.Equal(t, 1, g.RejectedConflict)
	list, _ = svc.List(ctx, t1, teachingschedule.ListQuery{}, true)
	require.Len(t, list.Items, 1)
	assert.Equal(t, "manual", list.Items[0].Source)
	assert.Equal(t, int16(3), list.Items[0].PeriodTo)

	cls, err := svc.ClassSchedule(ctx, admin, nil, w.class, "", "")
	require.NoError(t, err)
	assert.Len(t, cls.Days, 2, "Senin dan Selasa")
}
