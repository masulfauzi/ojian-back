package journal

import (
	"bytes"
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/idtime"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

type fakeRepo struct {
	sem        *semesterctx.Semester
	settings   *Settings
	schoolDays map[string]bool
	items      map[uuid.UUID]*Row
	students   []StudentRow
}

func (r *fakeRepo) SemesterByID(_ context.Context, _, id uuid.UUID) (*semesterctx.Semester, error) {
	if r.sem.ID == id {
		return r.sem, nil
	}
	return nil, nil
}
func (r *fakeRepo) ActiveSemester(context.Context, uuid.UUID) (*semesterctx.Semester, error) {
	return r.sem, nil
}
func (r *fakeRepo) School(context.Context, uuid.UUID) (*SchoolInfo, error) {
	return &SchoolInfo{Name: "SMK Uji", Timezone: "Asia/Jakarta"}, nil
}
func (r *fakeRepo) Settings(context.Context, uuid.UUID) (*Settings, error) { return r.settings, nil }
func (r *fakeRepo) UpsertSettings(_ context.Context, s *Settings) error    { r.settings = s; return nil }
func (r *fakeRepo) IsSchoolDay(_ context.Context, _ uuid.UUID, d date.Date) (bool, error) {
	return r.schoolDays[d.String()], nil
}
func (r *fakeRepo) UserName(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return "Bu Sari", nil
}

// Create meniru EXCLUDE ex_tj_teacher_no_overlap.
func (r *fakeRepo) Create(_ context.Context, j *Journal) error {
	for _, x := range r.items {
		if x.TeacherID == j.TeacherID && x.JournalDate.Equal(j.JournalDate) && x.ID != j.ID &&
			j.PeriodFrom <= x.PeriodTo && x.PeriodFrom <= j.PeriodTo {
			return ErrOverlap
		}
	}
	j.ID = uuid.New()
	cp := *j
	cp.DayOfWeek = int16(idtime.ISODow(j.JournalDate.Time))
	r.items[j.ID] = &Row{Journal: cp, ClassName: "XI RPL 1", SubjectName: "Basis Data"}
	return nil
}
func (r *fakeRepo) Update(_ context.Context, j *Journal) error {
	cp := *j
	r.items[j.ID].Journal = cp
	return nil
}
func (r *fakeRepo) Delete(_ context.Context, _, id uuid.UUID) error { delete(r.items, id); return nil }
func (r *fakeRepo) Find(_ context.Context, schoolID, id uuid.UUID) (*Row, error) {
	x, ok := r.items[id]
	if !ok || x.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	cp := *x
	return &cp, nil
}
func (r *fakeRepo) List(context.Context, ListFilter) ([]Row, int64, error) {
	out := []Row{}
	for _, x := range r.items {
		out = append(out, *x)
	}
	return out, int64(len(out)), nil
}
func (r *fakeRepo) Attendance(context.Context, []uuid.UUID, date.Date) (map[uuid.UUID]AttendanceCount, error) {
	return map[uuid.UUID]AttendanceCount{}, nil
}
func (r *fakeRepo) Students(context.Context, *Journal) ([]StudentRow, error) { return r.students, nil }
func (r *fakeRepo) SummaryByMonth(context.Context, ListFilter) ([]SummaryRow, error) {
	return []SummaryRow{{Key: "2026-10", Meetings: 2, Periods: 3}}, nil
}
func (r *fakeRepo) SummaryByClassSubject(context.Context, ListFilter) ([]SummaryRow, error) {
	return []SummaryRow{{ClassName: "XI RPL 1", SubjectName: "Basis Data", Meetings: 2, Periods: 3}}, nil
}
func (r *fakeRepo) SummaryByTeacher(context.Context, ListFilter) ([]SummaryRow, error) {
	return []SummaryRow{{TeacherName: "Bu Sari", Meetings: 2, Periods: 3}}, nil
}

type fakeSubjects map[uuid.UUID]bool

func (f fakeSubjects) IsUsable(_ context.Context, _, id uuid.UUID) (bool, error) { return f[id], nil }

type fakePerms map[uuid.UUID]bool

func (p fakePerms) HasPermission(_ context.Context, roleID uuid.UUID, _, _ string) (bool, error) {
	return p[roleID], nil
}

type fixture struct {
	svc            *Service
	repo           *fakeRepo
	clk            *clock.Fake
	teacher, other identity.Identity
	admin          identity.Identity
	subject, class uuid.UUID
}

// Hari ini: Senin 19 Oktober 2026 (WIB); jendela edit 14 hari.
func newFixture() *fixture {
	school := uuid.New()
	f := &fixture{subject: uuid.New(), class: uuid.New()}
	f.teacher = identity.Identity{UserID: uuid.New(), RoleID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleTeacher}
	f.other = identity.Identity{UserID: uuid.New(), RoleID: f.teacher.RoleID, SchoolID: &school, RoleCode: identity.RoleTeacher}
	f.admin = identity.Identity{UserID: uuid.New(), RoleID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleSchoolAdmin}
	f.repo = &fakeRepo{
		sem: &semesterctx.Semester{ID: uuid.New(), AcademicYearID: uuid.New(), AcademicYear: "2026/2027", Term: 1, IsActive: true,
			StartDate: date.MustParse("2026-07-13"), EndDate: date.MustParse("2026-12-19")},
		schoolDays: map[string]bool{}, items: map[uuid.UUID]*Row{}}
	for d := date.MustParse("2026-09-01"); !d.After(date.MustParse("2026-10-20")); d = date.Of(d.AddDate(0, 0, 1)) {
		if dow := idtime.ISODow(d.Time); dow <= 5 {
			f.repo.schoolDays[d.String()] = true
		}
	}
	loc, _ := time.LoadLocation("Asia/Jakarta")
	f.clk = clock.NewFake(time.Date(2026, 10, 19, 10, 0, 0, 0, loc))
	f.svc = NewService(f.repo, fakeSubjects{f.subject: true}, fakePerms{f.admin.RoleID: true}, f.clk, 3)
	return f
}

func (f *fixture) req(day string, from, to int16) JournalRequest {
	return JournalRequest{JournalDate: day, PeriodFrom: from, PeriodTo: to, ClassID: f.class, SubjectID: f.subject,
		Topic: "Pengantar basis data relasional"}
}

func code(t *testing.T, err error) string {
	t.Helper()
	ae, ok := apperror.As(err)
	require.True(t, ok, "%v", err)
	return string(ae.Code)
}

func TestCreateValidationOrder(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	cases := []struct {
		day      string
		from, to int16
		want     string
	}{
		{"2026-10-20", 1, 2, "JOURNAL_DATE_FUTURE"},
		{"2026-10-04", 1, 2, "JOURNAL_DATE_TOO_OLD"}, // 15 hari ke belakang
		{"2026-10-18", 1, 2, "NOT_SCHOOL_DAY"},       // Minggu
		{"2026-10-19", 0, 2, "JOURNAL_PERIOD_INVALID"},
		{"2026-10-19", 3, 2, "JOURNAL_PERIOD_INVALID"},
		{"2026-10-19", 1, 13, "JOURNAL_PERIOD_INVALID"}, // > max_period 12
	}
	for _, c := range cases {
		_, err := f.svc.Create(ctx, f.teacher, "", "", f.req(c.day, c.from, c.to))
		assert.Equal(t, c.want, code(t, err), c.day)
	}
	// Batas tepat: 14 hari ke belakang (Senin 5 Okt) masih boleh.
	_, err := f.svc.Create(ctx, f.teacher, "", "", f.req("2026-10-05", 1, 2))
	require.NoError(t, err)

	short := f.req("2026-10-19", 1, 2)
	short.Topic = " ab "
	_, err = f.svc.Create(ctx, f.teacher, "", "", short)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "materi minimal 3 karakter setelah trim")
	badSubject := f.req("2026-10-19", 1, 2)
	badSubject.SubjectID = uuid.New()
	_, err = f.svc.Create(ctx, f.teacher, "", "", badSubject)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "mapel nonaktif/tidak ada")

	// Semester yang dipilih berbeda dari tanggal.
	f.repo.sem.EndDate = date.MustParse("2026-10-15")
	_, err = f.svc.Create(ctx, f.teacher, "", "", f.req("2026-10-19", 1, 2))
	assert.Equal(t, "JOURNAL_DATE_OUTSIDE_SEMESTER", code(t, err))
	f.repo.sem.EndDate = date.MustParse("2026-12-19")

	ok, err := f.svc.Create(ctx, f.teacher, "", "", f.req("2026-10-19", 1, 2))
	require.NoError(t, err)
	assert.Equal(t, "Senin", ok.DayName)
	assert.Equal(t, 2, ok.Periods)
	assert.True(t, ok.Editable)
	_, err = f.svc.Create(ctx, f.teacher, "", "", f.req("2026-10-19", 2, 3))
	ae, _ := apperror.As(err)
	require.NotNil(t, ae)
	assert.Equal(t, "JOURNAL_PERIOD_OVERLAP", string(ae.Code))
	assert.Equal(t, 409, ae.HTTPStatus())
	_, err = f.svc.Create(ctx, f.other, "", "", f.req("2026-10-19", 1, 2))
	require.NoError(t, err, "dua guru boleh mengajar jam yang sama")

	_, err = f.svc.Create(ctx, f.teacher, uuid.NewString(), "", f.req("2026-10-19", 3, 3))
	assert.Equal(t, "SEMESTER_NOT_FOUND", code(t, err))
	platform := identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}
	_, err = f.svc.Create(ctx, platform, "", "", f.req("2026-10-19", 3, 3))
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
}

func TestEditWindowAndOwnership(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	j, err := f.svc.Create(ctx, f.teacher, "", "", f.req("2026-10-05", 1, 2))
	require.NoError(t, err)

	_, err = f.svc.Get(ctx, f.other, j.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound), "jurnal guru lain 404")
	_, err = f.svc.Update(ctx, f.other, "", "", j.ID, f.req("2026-10-05", 1, 2))
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))
	assert.True(t, apperror.HasCode(f.svc.Delete(ctx, f.other, j.ID), apperror.CodeNotFound))

	upd := f.req("2026-10-05", 1, 3)
	upd.Notes = "  lanjut praktikum "
	res, err := f.svc.Update(ctx, f.teacher, "", "", j.ID, upd)
	require.NoError(t, err)
	assert.Equal(t, int16(3), res.PeriodTo)
	assert.Equal(t, "lanjut praktikum", *res.Notes)
	assert.Equal(t, f.teacher.UserID, *f.repo.items[j.ID].UpdatedBy)

	// Sehari kemudian, jurnal tanggal 5 Okt keluar dari jendela 14 hari → terkunci.
	f.clk.Advance(24 * time.Hour)
	_, err = f.svc.Update(ctx, f.teacher, "", "", j.ID, upd)
	assert.Equal(t, "JOURNAL_LOCKED", code(t, err))
	assert.Equal(t, "JOURNAL_LOCKED", code(t, f.svc.Delete(ctx, f.teacher, j.ID)))
	got, err := f.svc.Get(ctx, f.teacher, j.ID)
	require.NoError(t, err)
	assert.False(t, got.Editable)

	assert.True(t, editable(date.MustParse("2026-10-19"), date.MustParse("2026-10-19"), 0), "hari ini, jendela 0")
	assert.False(t, editable(date.MustParse("2026-10-20"), date.MustParse("2026-10-19"), 14), "besok")
}

func TestStudentsAttendanceAndAccess(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	past, err := f.svc.Create(ctx, f.teacher, "", "", f.req("2026-10-16", 1, 2))
	require.NoError(t, err)
	present, late := "present", "late"
	f.repo.students = []StudentRow{{Name: "A", Status: &present}, {Name: "B", Status: &late}, {Name: "C"}}

	res, err := f.svc.Students(ctx, f.teacher, nil, past.ID)
	require.NoError(t, err)
	assert.Equal(t, AttendanceSummary{Total: 3, Present: 1, Late: 1, Absent: 1}, res.Summary, "hari lampau tanpa baris = alpa")
	assert.Equal(t, "absent", *res.Students[2].Status)

	f.repo.students[2].NotRequired = true
	res, err = f.svc.Students(ctx, f.teacher, nil, past.ID)
	require.NoError(t, err)
	assert.Nil(t, res.Students[2].Status, "belum terdaftar pada tanggal jurnal: bukan alpa")
	assert.Equal(t, AttendanceSummary{Total: 3, Present: 1, Late: 1, NotYet: 1}, res.Summary)
	f.repo.students[2].NotRequired = false

	today, err := f.svc.Create(ctx, f.teacher, "", "", f.req("2026-10-19", 1, 2))
	require.NoError(t, err)
	res, err = f.svc.Students(ctx, f.admin, nil, today.ID)
	require.NoError(t, err, "admin sekolah yang sama boleh")
	assert.Nil(t, res.Students[2].Status, "hari ini tanpa baris = null")
	assert.Equal(t, 1, res.Summary.NotYet)

	_, err = f.svc.Students(ctx, f.other, nil, today.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound), "guru lain 404")
}

func TestSanitizeFilename(t *testing.T) {
	assert.Equal(t, "jurnal-mengajar_bu-sari-s-pd_2026-2027-ganjil",
		SanitizeFilename("jurnal-mengajar", "Bu Sari, S.Pd.", "2026/2027 Ganjil"))
	assert.Equal(t, "jurnal-mengajar_etc-passwd", SanitizeFilename("jurnal-mengajar", "../../etc/passwd\r\n\""))
	assert.Equal(t, "jurnal", SanitizeFilename("///"))
}

func TestExportWorkbook(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	inj := []string{"=HYPERLINK(\"http://x\",\"klik\")", "+1+1", "-2+3", "@SUM(A1)"}
	for i, topic := range inj {
		r := f.req([]string{"2026-10-13", "2026-10-14", "2026-10-15", "2026-10-16"}[i], 1, int16(1+i%2))
		r.Topic = topic
		_, err := f.svc.Create(ctx, f.teacher, "", "", r)
		require.NoError(t, err)
	}
	city, head := "Semarang", "Drs. Budi"
	f.repo.settings = &Settings{SchoolID: *f.teacher.SchoolID, MaxPeriod: 12, EditWindowDays: 14, ScheduleMinOccurrences: 2,
		ReportCity: &city, PrincipalName: &head}

	_, err := f.svc.Export(ctx, f.teacher, ExportQuery{IncludeAttendance: true}, true)
	assert.Equal(t, "EXPORT_TOO_LARGE", code(t, err), "batas baris (3)")
	f.svc.maxRows = 100
	file, err := f.svc.Export(ctx, f.teacher, ExportQuery{IncludeAttendance: true}, true)
	require.NoError(t, err)
	assert.Equal(t, "jurnal-mengajar_bu-sari_2026-2027-ganjil.xlsx", file.Filename)

	x, err := excelize.OpenReader(bytes.NewReader(file.Data))
	require.NoError(t, err)
	defer x.Close()
	assert.Equal(t, []string{"Jurnal Mengajar", "Rekap"}, x.GetSheetList())
	title, _ := x.GetCellValue("Jurnal Mengajar", "A1")
	assert.Equal(t, "JURNAL MENGAJAR GURU", title)
	header, _ := x.GetRows("Jurnal Mengajar")
	assert.Equal(t, []string{"No", "Hari", "Tanggal", "Jam Ke", "Kelas", "Mata Pelajaran", "Materi", "Jml JP",
		"Siswa", "H", "T", "I", "S", "A", "Keterangan"}, header[7])
	topics := map[string]bool{}
	for row := 9; row <= 12; row++ {
		c := "G" + itoa(row)
		v, _ := x.GetCellValue("Jurnal Mengajar", c)
		topics[v] = true
		formula, _ := x.GetCellFormula("Jurnal Mengajar", c)
		assert.Empty(t, formula, "sel %s bukan rumus", c)
		typ, _ := x.GetCellType("Jurnal Mengajar", c)
		assert.Contains(t, []excelize.CellType{excelize.CellTypeSharedString, excelize.CellTypeInlineString}, typ, c)
	}
	for _, s := range inj {
		assert.True(t, topics[s], "materi %q tersimpan apa adanya", s)
	}
	dateType, _ := x.GetCellType("Jurnal Mengajar", "C9")
	assert.NotEqual(t, excelize.CellTypeSharedString, dateType, "tanggal bukan teks")
	totalLabel, _ := x.GetCellValue("Jurnal Mengajar", "A13")
	totalJP, _ := x.GetCellValue("Jurnal Mengajar", "H13")
	assert.Equal(t, "Total Jam Pelajaran", totalLabel)
	assert.Equal(t, "6", totalJP)
	sign, _ := x.GetCellValue("Jurnal Mengajar", "B20")
	assert.Equal(t, "Drs. Budi", sign)
	recap, _ := x.GetRows("Rekap")
	assert.Equal(t, []string{"1", "XI RPL 1", "Basis Data", "2", "3"}, recap[1])

	all, err := f.svc.Export(ctx, f.admin, ExportQuery{IncludeAttendance: false}, false)
	require.NoError(t, err)
	assert.Equal(t, "jurnal-mengajar_semua-guru_2026-2027-ganjil.xlsx", all.Filename)
	y, err := excelize.OpenReader(bytes.NewReader(all.Data))
	require.NoError(t, err)
	defer y.Close()
	assert.Equal(t, []string{"Jurnal", "Rekap Guru"}, y.GetSheetList())
	rows, _ := y.GetRows("Jurnal")
	assert.Equal(t, []string{"No", "Guru", "Hari", "Tanggal", "Jam Ke", "Kelas", "Mata Pelajaran", "Materi", "Jml JP", "Keterangan"}, rows[4])
	for row := 6; row <= 9; row++ {
		formula, _ := y.GetCellFormula("Jurnal", "H"+itoa(row))
		assert.Empty(t, formula)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
