package teachingassignment

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

func i16(v int16) *int16 { return &v }

func TestCheckAllocation(t *testing.T) {
	assert.Nil(t, CheckAllocation(nil, 100, 40), "tanpa alokasi tidak dibatasi")
	assert.Nil(t, CheckAllocation(i16(4), 2, 2), "tepat sama dengan alokasi boleh")
	o := CheckAllocation(i16(4), 3, 2)
	require.NotNil(t, o)
	assert.Equal(t, Overflow{Allocated: 4, Assigned: 3, Requested: 2}, *o)
	assert.Equal(t, 1, o.Remaining())
	assert.Equal(t, 0, Overflow{Allocated: 4, Assigned: 6, Requested: 1}.Remaining(), "sisa tidak negatif")

	err := o.Error("X-1", "Matematika")
	ae, ok := apperror.As(err)
	require.True(t, ok)
	assert.Equal(t, CodeAllocationExceeded, ae.Code)
	assert.Equal(t, 422, ae.Status)
	assert.Contains(t, ae.Message, "Matematika di kelas X-1 melebihi alokasi kurikulum")
	assert.Contains(t, ae.Message, "sisa 1 JP")
}

func TestRecapMath(t *testing.T) {
	set := DefaultSettings(uuid.New())
	cases := []struct {
		teaching int
		duty     float64
		total    float64
		status   string
	}{
		{0, 0, 0, LoadBelow},
		{22, 1.5, 23.5, LoadBelow},
		{22, 2, 24, LoadOK},
		{38, 2.04, 40, LoadOK}, // dibulatkan satu desimal
		{40, 0.5, 40.5, LoadAbove},
	}
	for _, c := range cases {
		it := workloadItem(TeacherLoad{TeachingHours: c.teaching, DutyHours: c.duty}, set)
		assert.Equal(t, c.total, it.TotalHours, "%d + %v", c.teaching, c.duty)
		assert.Equal(t, c.status, it.Status, "%d + %v", c.teaching, c.duty)
	}
	assert.Equal(t, LoadOK, LoadStatus(10, 10, 10))
	assert.Equal(t, 0.3, RoundHours(0.1+0.2))
	assert.Equal(t, "1.5", fmtHours(1.5))
	assert.Equal(t, "2", fmtHours(2))
}

func TestMapClasses(t *testing.T) {
	x1, x2, x3 := uuid.New(), uuid.New(), uuid.New()
	src := []CopySource{
		{ClassID: x1, ClassName: "X-1", SubjectName: "MTK"},
		{ClassID: x2, ClassName: " x-2 ", SubjectName: "MTK"},
		{ClassID: x3, ClassName: "X-3", SubjectName: "MTK"},
		{ClassID: x3, ClassName: "X-3", SubjectName: "BIN"},
	}
	// Satu tahun pelajaran: kelas sama berdasarkan id.
	same := []ClassInfo{{ID: x1, Name: "X-1"}, {ID: x2, Name: "X-2"}}
	plans, skipped, unmapped := MapClasses(src, true, same)
	require.Len(t, plans, 2)
	assert.Equal(t, x1, plans[0].TargetClass.ID)
	assert.Len(t, skipped, 2)
	assert.Equal(t, []string{"X-3"}, unmapped, "tanpa duplikat")

	// Lintas tahun: berdasarkan nama (tanpa membedakan huruf besar/kecil dan spasi).
	y1, y2 := uuid.New(), uuid.New()
	next := []ClassInfo{{ID: y1, Name: "X-1"}, {ID: y2, Name: "X-2"}}
	plans, skipped, unmapped = MapClasses(src, false, next)
	require.Len(t, plans, 2)
	assert.Equal(t, y1, plans[0].TargetClass.ID)
	assert.Equal(t, y2, plans[1].TargetClass.ID, "\" x-2 \" cocok dengan X-2")
	assert.Len(t, skipped, 2)
	assert.Equal(t, []string{"X-3"}, unmapped)

	// id kelas lama tidak dipakai lintas tahun.
	plans, _, _ = MapClasses([]CopySource{{ClassID: y1, ClassName: "XI-1"}}, false, next)
	assert.Empty(t, plans)
}

func TestEvaluatePairs(t *testing.T) {
	c10, c11 := ClassInfo{ID: uuid.New(), Name: "X-1", GradeLevel: 10}, ClassInfo{ID: uuid.New(), Name: "XI-1", GradeLevel: 11}
	mtk, bin, art := uuid.New(), uuid.New(), uuid.New()
	allocs := []Allocation{{GradeLevel: 10, SubjectID: mtk, HoursPerWeek: 4}, {GradeLevel: 10, SubjectID: bin, HoursPerWeek: 3},
		{GradeLevel: 11, SubjectID: mtk, HoursPerWeek: 2}}
	assigned := map[Pair]int{{c10.ID, mtk}: 4, {c10.ID, bin}: 1, {c11.ID, mtk}: 3, {c11.ID, art}: 2}
	teachers := map[Pair]int{{c10.ID, mtk}: 2, {c10.ID, bin}: 1, {c11.ID, mtk}: 1, {c11.ID, art}: 1}
	got := map[Pair]string{}
	for _, st := range EvaluatePairs([]ClassInfo{c10, c11}, allocs, assigned, teachers) {
		got[Pair{st.Class.ID, st.SubjectID}] = st.Status
	}
	assert.Equal(t, map[Pair]string{
		{c10.ID, mtk}: PairComplete, {c10.ID, bin}: PairUnder, {c11.ID, mtk}: PairOver, {c11.ID, art}: PairNoAllocation,
	}, got)
	none := EvaluatePairs([]ClassInfo{c10}, allocs, map[Pair]int{}, map[Pair]int{})
	for _, st := range none {
		assert.Equal(t, PairUnassigned, st.Status)
	}
}

func TestImportRowParsing(t *testing.T) {
	t1, t2, t3 := uuid.New(), uuid.New(), uuid.New()
	cls := ClassInfo{ID: uuid.New(), Name: "X-1", GradeLevel: 10}
	mtk := SubjectInfo{ID: uuid.New(), Code: "MTK", Name: "Matematika", IsActive: true}
	r := newResolver([]TeacherInfo{{ID: t1, Name: "Bu Sari", Username: "198501012010012001"},
		{ID: t2, Name: "Pak Budi", Username: "budi"}, {ID: t3, Name: "Pak Budi", Username: "budi2"}},
		map[uuid.UUID]ClassInfo{cls.ID: cls}, map[uuid.UUID]SubjectInfo{mtk.ID: mtk})

	req, err := r.row(map[string]string{"guru": "198501012010012001", "kelas": " x-1", "mapel": "mtk", "jp": "4", "peran": "Tim"})
	require.NoError(t, err)
	assert.Equal(t, AssignmentRequest{TeacherID: t1, ClassID: cls.ID, SubjectID: mtk.ID, HoursPerWeek: 4, Role: RoleTeam}, req)
	req, err = r.row(map[string]string{"guru": "bu sari", "kelas": "X-1", "mapel": "Matematika", "jp": "2"})
	require.NoError(t, err, "nama guru unik dan nama mapel")
	assert.Equal(t, t1, req.TeacherID)
	assert.Equal(t, "", req.Role)

	_, err = r.row(map[string]string{"guru": "Pak Budi", "kelas": "XI-9", "mapel": "FIS", "jp": "2,5", "peran": "kepala"})
	msg := errorMessage(err)
	for _, want := range []string{"guru: nama guru ganda", "kelas: kelas XI-9 tidak ada", "mapel: mapel FIS tidak ditemukan",
		"jp: wajib bilangan bulat", "peran: isi utama atau tim"} {
		assert.Contains(t, msg, want)
	}
	_, err = r.row(map[string]string{"guru": "", "kelas": "", "mapel": "", "jp": "41"})
	assert.Contains(t, errorMessage(err), "guru: wajib diisi")
	assert.Contains(t, errorMessage(err), "jp: wajib bilangan bulat 1 sampai 40")
}

// ---- service dengan repository palsu ----

type fakeTx struct{}

func (fakeTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

// fakeRepo mengimplementasikan bagian Repository yang dipakai CreateAssignment; method lain panic
// (interface tertanam bernilai nil).
type fakeRepo struct {
	Repository
	sem      *semesterctx.Semester
	classes  []ClassInfo
	subjects []SubjectInfo
	teachers map[uuid.UUID]TeacherInfo
	alloc    map[Pair]int16 // per (kelas, mapel) untuk kemudahan
	rows     []Assignment
}

func (f *fakeRepo) ActiveSemester(context.Context, uuid.UUID) (*semesterctx.Semester, error) { return f.sem, nil }
func (f *fakeRepo) SemesterByID(_ context.Context, _, id uuid.UUID) (*semesterctx.Semester, error) {
	if id == f.sem.ID {
		return f.sem, nil
	}
	return nil, nil
}
func (f *fakeRepo) Classes(context.Context, uuid.UUID, uuid.UUID) ([]ClassInfo, error) { return f.classes, nil }
func (f *fakeRepo) Subjects(context.Context, uuid.UUID) ([]SubjectInfo, error)         { return f.subjects, nil }
func (f *fakeRepo) Teachers(_ context.Context, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]TeacherInfo, error) {
	out := map[uuid.UUID]TeacherInfo{}
	for _, id := range ids {
		if t, ok := f.teachers[id]; ok {
			out[id] = t
		}
	}
	return out, nil
}
func (f *fakeRepo) LockPair(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error { return nil }
func (f *fakeRepo) AssignmentExists(_ context.Context, _, teacher, class, subject uuid.UUID) (bool, error) {
	for _, r := range f.rows {
		if r.TeacherID == teacher && r.ClassID == class && r.SubjectID == subject {
			return true, nil
		}
	}
	return false, nil
}
func (f *fakeRepo) MainExists(_ context.Context, _, class, subject uuid.UUID, exclude *uuid.UUID) (bool, error) {
	for _, r := range f.rows {
		if r.ClassID == class && r.SubjectID == subject && r.Role == RoleMain && (exclude == nil || *exclude != r.ID) {
			return true, nil
		}
	}
	return false, nil
}
func (f *fakeRepo) AllocationFor(_ context.Context, _ uuid.UUID, grade int16, subject uuid.UUID) (*int16, error) {
	for p, h := range f.alloc {
		if p.SubjectID == subject {
			for _, c := range f.classes {
				if c.ID == p.ClassID && c.GradeLevel == grade {
					h := h
					return &h, nil
				}
			}
		}
	}
	return nil, nil
}
func (f *fakeRepo) AssignedHours(_ context.Context, _, class, subject uuid.UUID, _ *uuid.UUID) (int, error) {
	n := 0
	for _, r := range f.rows {
		if r.ClassID == class && r.SubjectID == subject {
			n += int(r.HoursPerWeek)
		}
	}
	return n, nil
}
func (f *fakeRepo) CreateAssignment(_ context.Context, a *Assignment) error {
	a.ID = uuid.New()
	f.rows = append(f.rows, *a)
	return nil
}
func (f *fakeRepo) FindAssignment(_ context.Context, _, id uuid.UUID) (*AssignmentRow, error) {
	for _, r := range f.rows {
		if r.ID == id {
			return &AssignmentRow{Assignment: r}, nil
		}
	}
	return nil, ErrNotFound
}

func TestCreateAssignmentRules(t *testing.T) {
	school := uuid.New()
	sem := &semesterctx.Semester{ID: uuid.New(), AcademicYearID: uuid.New(), AcademicYear: "2026/2027", Term: 1, IsActive: true}
	cls := ClassInfo{ID: uuid.New(), AcademicYearID: sem.AcademicYearID, Name: "X-1", GradeLevel: 10}
	mtk := SubjectInfo{ID: uuid.New(), Code: "MTK", Name: "Matematika", IsActive: true}
	old := SubjectInfo{ID: uuid.New(), Code: "OLD", Name: "Lama", IsActive: false}
	t1, t2, staff, inactive := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	repo := &fakeRepo{sem: sem, classes: []ClassInfo{cls}, subjects: []SubjectInfo{mtk, old},
		teachers: map[uuid.UUID]TeacherInfo{t1: {ID: t1, IsTeacher: true}, t2: {ID: t2, IsTeacher: true},
			staff: {ID: staff, IsTeacher: false}, inactive: {ID: inactive, IsTeacher: false}},
		alloc: map[Pair]int16{{cls.ID, mtk.ID}: 4}}
	svc := NewService(repo, fakeTx{}, clock.NewFake(time.Date(2026, 8, 1, 8, 0, 0, 0, time.UTC)))
	admin := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleSchoolAdmin}
	ctx := context.Background()
	req := func(teacher uuid.UUID, hours int16, role string) AssignmentRequest {
		return AssignmentRequest{TeacherID: teacher, ClassID: cls.ID, SubjectID: mtk.ID, HoursPerWeek: hours, Role: role}
	}
	code := func(err error) apperror.Code {
		ae, ok := apperror.As(err)
		require.True(t, ok, "%v", err)
		return ae.Code
	}

	// Cek role guru: bukan guru, guru nonaktif, dan pengguna sekolah lain (tidak ditemukan).
	for _, id := range []uuid.UUID{staff, inactive, uuid.New()} {
		_, err := svc.CreateAssignment(ctx, admin, nil, req(id, 2, ""), "", "")
		assert.Equal(t, CodeNotTeacher, code(err))
	}
	assert.Empty(t, repo.rows)

	// Pengguna platform tidak bisa menulis penugasan (created_by harus pengguna sekolah).
	_, err := svc.CreateAssignment(ctx, identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}, &school,
		req(t1, 2, ""), "", "")
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))

	// Kelas di luar tahun pelajaran dan mapel nonaktif.
	bad := req(t1, 2, "")
	bad.ClassID = uuid.New()
	_, err = svc.CreateAssignment(ctx, admin, nil, bad, "", "")
	assert.Equal(t, CodeClassNotInYear, code(err))
	bad = req(t1, 2, "")
	bad.SubjectID = old.ID
	_, err = svc.CreateAssignment(ctx, admin, nil, bad, "", "")
	assert.Equal(t, CodeSubjectInactive, code(err))

	// Peran otomatis: pertama main, berikutnya team; total JP dibatasi alokasi.
	_, err = svc.CreateAssignment(ctx, admin, nil, req(t1, 3, ""), "", "")
	require.NoError(t, err)
	assert.Equal(t, RoleMain, repo.rows[0].Role)
	_, err = svc.CreateAssignment(ctx, admin, nil, req(t1, 1, ""), "", "")
	assert.Equal(t, CodeAssignmentExists, code(err))
	_, err = svc.CreateAssignment(ctx, admin, nil, req(t2, 1, RoleMain), "", "")
	assert.Equal(t, CodeMainExists, code(err))
	_, err = svc.CreateAssignment(ctx, admin, nil, req(t2, 2, ""), "", "")
	assert.Equal(t, CodeAllocationExceeded, code(err), "3 + 2 > 4")
	_, err = svc.CreateAssignment(ctx, admin, nil, req(t2, 1, ""), "", "")
	require.NoError(t, err, "3 + 1 = 4")
	assert.Equal(t, RoleTeam, repo.rows[1].Role)
}

func TestSKDocuments(t *testing.T) {
	doc := &skDoc{School: "SMA Uji", Semester: "Ganjil", AcademicYear: "2026/2027", Number: "421/001/2026", Date: "13 Juli 2026",
		City: "Semarang", PrincipalName: "Drs. Ahmad", PrincipalNIP: "196801011990031001", TotalTeaching: 7,
		Teachers: []skTeacher{
			{Name: "Bu Sari", NIP: "198501012010012001", Teaching: 6, DutyHours: 2, Total: 8, Duties: []string{"Wali Kelas X-1 (2 JP)"},
				Lines: []skLine{{Subject: "Matematika", Classes: []string{"X-1", "X-2*"}, Hours: 6}}},
			{Name: "Pak Budi", Teaching: 1, Total: 1, Lines: []skLine{{Subject: "Matematika", Classes: []string{"X-2"}, Hours: 1}}},
		}}
	pdf, err := RenderSKPDF(doc)
	require.NoError(t, err)
	assert.Equal(t, "%PDF", string(pdf[:4]))

	data, err := buildSKWorkbook(doc)
	require.NoError(t, err)
	f, err := excelize.OpenReader(bytes.NewReader(data))
	require.NoError(t, err)
	defer f.Close()
	v, _ := f.GetCellValue("Lampiran SK", "A2")
	assert.Contains(t, v, "421/001/2026")
	v, _ = f.GetCellValue("Lampiran SK", "D7")
	assert.Equal(t, "X-1, X-2*", v)
	v, _ = f.GetCellValue("Lampiran SK", "H7")
	assert.Equal(t, "8", v)

	assert.Equal(t, "198501012010012001", nipOf("198501012010012001"))
	assert.Equal(t, "", nipOf("budi"))
	assert.Equal(t, "sk-pembagian-tugas-mengajar_2026-2027-ganjil", sanitize("sk-pembagian-tugas-mengajar", "2026/2027 Ganjil"))
}
