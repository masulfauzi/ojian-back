package student

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// ---- fakes (tanpa database) ----

type fakeRepo struct {
	students map[uuid.UUID]*Student
	names    map[uuid.UUID]string // user_id → nama akun
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{students: map[uuid.UUID]*Student{}, names: map[uuid.UUID]string{}}
}

func (r *fakeRepo) Create(_ context.Context, s *Student) error {
	s.ID = uuid.New()
	cp := *s
	r.students[s.ID] = &cp
	return nil
}

func (r *fakeRepo) Find(_ context.Context, schoolID, id uuid.UUID) (*Student, error) {
	s, ok := r.students[id]
	if !ok || s.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	cp := *s
	return &cp, nil
}

func (r *fakeRepo) FindByUser(_ context.Context, userID uuid.UUID) (*Student, error) {
	for _, s := range r.students {
		if s.UserID == userID {
			return s, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) FindRow(ctx context.Context, schoolID, id uuid.UUID, _ *uuid.UUID) (*StudentRow, error) {
	s, err := r.Find(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	return &StudentRow{Student: *s, Name: r.names[s.UserID], Username: s.NISN, AccountActive: s.Status == StatusActive}, nil
}

func (r *fakeRepo) List(context.Context, ListFilter) ([]StudentRow, int64, error) { return nil, 0, nil }

func (r *fakeRepo) exists(schoolID uuid.UUID, match func(*Student) bool, excludeID uuid.UUID) bool {
	for _, s := range r.students {
		if s.SchoolID == schoolID && s.ID != excludeID && match(s) {
			return true
		}
	}
	return false
}

func (r *fakeRepo) NISExists(_ context.Context, schoolID uuid.UUID, nis string, excludeID uuid.UUID) (bool, error) {
	return r.exists(schoolID, func(s *Student) bool { return s.NIS == nis }, excludeID), nil
}

func (r *fakeRepo) NISNExists(_ context.Context, schoolID uuid.UUID, nisn string, excludeID uuid.UUID) (bool, error) {
	return r.exists(schoolID, func(s *Student) bool { return s.NISN == nisn }, excludeID), nil
}

func (r *fakeRepo) Update(_ context.Context, s *Student) error {
	cp := *s
	r.students[s.ID] = &cp
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, _, id uuid.UUID) error {
	delete(r.students, id)
	return nil
}

func (r *fakeRepo) ClassHistory(context.Context, uuid.UUID, uuid.UUID) ([]ClassHistoryRow, error) {
	return nil, nil
}

func (r *fakeRepo) Statuses(context.Context, uuid.UUID, []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, nil
}

func (r *fakeRepo) SetStatus(_ context.Context, _ uuid.UUID, ids []uuid.UUID, status string) ([]uuid.UUID, error) {
	var users []uuid.UUID
	for _, id := range ids {
		r.students[id].Status = status
		users = append(users, r.students[id].UserID)
	}
	return users, nil
}

type fakeAccounts struct {
	repo      *fakeRepo
	accounts  map[uuid.UUID]*AccountInput
	active    map[uuid.UUID]bool
	usernames map[string]bool
}

func (a *fakeAccounts) CreateStudentAccount(_ context.Context, _ uuid.UUID, in AccountInput) (uuid.UUID, error) {
	if a.usernames[in.NISN] {
		return uuid.Nil, apperror.Conflict("NISN " + in.NISN + " sudah dipakai akun lain")
	}
	id := uuid.New()
	cp := in
	a.accounts[id], a.active[id], a.usernames[in.NISN] = &cp, true, true
	a.repo.names[id] = in.Name
	return id, nil
}

func (a *fakeAccounts) UpdateStudentAccount(_ context.Context, id uuid.UUID, in AccountInput) error {
	a.accounts[id].Name, a.accounts[id].NISN = in.Name, in.NISN
	a.repo.names[id] = in.Name
	return nil
}

func (a *fakeAccounts) SetAccountActive(_ context.Context, id uuid.UUID, active bool) error {
	a.active[id] = active
	return nil
}

func (a *fakeAccounts) DeleteAccount(_ context.Context, id uuid.UUID) error {
	delete(a.accounts, id)
	return nil
}

type fakeClasses struct {
	active  *uuid.UUID
	classes map[string]uuid.UUID // nama (huruf kecil) → id
	placed  map[uuid.UUID]uuid.UUID
}

func (c *fakeClasses) ActiveSemesterID(context.Context, uuid.UUID) (*uuid.UUID, error) {
	return c.active, nil
}

func (c *fakeClasses) PlaceInActiveSemester(_ context.Context, _, studentID, classID uuid.UUID) error {
	c.placed[studentID] = classID
	return nil
}

func (c *fakeClasses) ClassIDByName(_ context.Context, _ uuid.UUID, name string) (uuid.UUID, error) {
	if id, ok := c.classes[strings.ToLower(name)]; ok {
		return id, nil
	}
	return uuid.Nil, apperror.NotFound("Kelas " + name + " tidak ditemukan pada tahun pelajaran semester aktif")
}

type passTx struct{}

func (passTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

// ---- fixture ----

type fixture struct {
	svc      *Service
	repo     *fakeRepo
	accounts *fakeAccounts
	classes  *fakeClasses
	actor    identity.Identity
	classX1  uuid.UUID
}

func newFixture() *fixture {
	repo := newFakeRepo()
	sem, school, x1 := uuid.New(), uuid.New(), uuid.New()
	f := &fixture{
		repo:     repo,
		accounts: &fakeAccounts{repo: repo, accounts: map[uuid.UUID]*AccountInput{}, active: map[uuid.UUID]bool{}, usernames: map[string]bool{}},
		classes:  &fakeClasses{active: &sem, classes: map[string]uuid.UUID{"x-1": x1}, placed: map[uuid.UUID]uuid.UUID{}},
		actor:    identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleSchoolAdmin},
		classX1:  x1,
	}
	f.svc = NewService(repo, f.accounts, f.classes, passTx{}, validator.New().Struct)
	return f
}

func requireCode(t *testing.T, err error, code apperror.Code) {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok, "error harus *apperror.Error, didapat %T (%v)", err, err)
	assert.Equal(t, code, appErr.Code, appErr.Message)
}

func validStudent() CreateStudentRequest {
	return CreateStudentRequest{StudentInput: StudentInput{
		Name: "Siti Aminah", NISN: "0012345678", NIS: "2026001", Gender: "p", BirthDate: "2010-05-17",
	}}
}

// ---- tests ----

func TestCreate_AccountUsesNISNAndRandomPassword(t *testing.T) {
	f := newFixture()
	req := validStudent()
	req.ClassID = &f.classX1

	res, err := f.svc.Create(context.Background(), f.actor, req)
	require.NoError(t, err)
	assert.Len(t, res.InitialPassword, 8, "password acak dibuat bila kosong")
	assert.Equal(t, "0012345678", f.accounts.accounts[res.UserID].NISN)
	assert.Equal(t, res.InitialPassword, f.accounts.accounts[res.UserID].Password)
	assert.Equal(t, "P", *res.Gender)
	assert.Equal(t, "2010-05-17", res.BirthDate.String())
	assert.Equal(t, StatusActive, res.Status)
	assert.Equal(t, f.classX1, f.classes.placed[res.ID], "ditempatkan di kelas pada semester aktif")

	// Password yang diberikan dipakai apa adanya dan tidak dikembalikan.
	req2 := validStudent()
	req2.NISN, req2.NIS, req2.Password = "0012345679", "2026002", "rahasia123"
	res2, err := f.svc.Create(context.Background(), f.actor, req2)
	require.NoError(t, err)
	assert.Empty(t, res2.InitialPassword)
}

func TestCreate_UniqueNISAndNISN(t *testing.T) {
	f := newFixture()
	_, err := f.svc.Create(context.Background(), f.actor, validStudent())
	require.NoError(t, err)

	dupNIS := validStudent()
	dupNIS.NISN = "0099999999"
	_, err = f.svc.Create(context.Background(), f.actor, dupNIS)
	requireCode(t, err, apperror.Conflict("").Code)

	dupNISN := validStudent()
	dupNISN.NIS = "9999"
	_, err = f.svc.Create(context.Background(), f.actor, dupNISN)
	requireCode(t, err, apperror.CodeConflict)
}

func TestUpdate_StatusTogglesAccount(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	created, err := f.svc.Create(ctx, f.actor, validStudent())
	require.NoError(t, err)

	req := UpdateStudentRequest{StudentInput: validStudent().StudentInput, Status: StatusGraduated}
	req.Name = "Siti A"
	res, err := f.svc.Update(ctx, f.actor, nil, created.ID, req)
	require.NoError(t, err)
	assert.Equal(t, StatusGraduated, res.Status)
	assert.NotNil(t, res.StatusChangedAt)
	assert.False(t, f.accounts.active[created.UserID], "status lulus menonaktifkan akun")
	assert.Equal(t, "Siti A", f.accounts.accounts[created.UserID].Name)

	req.Status = StatusActive
	_, err = f.svc.Update(ctx, f.actor, nil, created.ID, req)
	require.NoError(t, err)
	assert.True(t, f.accounts.active[created.UserID])
}

func TestDelete_RemovesStudentAndAccount(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	created, err := f.svc.Create(ctx, f.actor, validStudent())
	require.NoError(t, err)

	other := uuid.New()
	_, err = f.svc.Get(ctx, identity.Identity{UserID: uuid.New(), SchoolID: &other}, nil, created.ID)
	requireCode(t, err, apperror.CodeNotFound) // isolasi sekolah

	require.NoError(t, f.svc.Delete(ctx, f.actor, nil, created.ID))
	assert.NotContains(t, f.repo.students, created.ID)
	assert.NotContains(t, f.accounts.accounts, created.UserID)
}

func TestImport_ReportsPerRow(t *testing.T) {
	f := newFixture()
	_, err := f.svc.Create(context.Background(), f.actor, validStudent()) // NIS 2026001 sudah ada
	require.NoError(t, err)

	file := excelize.NewFile()
	sheet := file.GetSheetName(0)
	rows := [][]any{
		{"nisn", "nis", "nama", "jenis_kelamin", "tanggal_lahir", "kelas"},
		{"0011111111", "A1", "Budi", "Laki-laki", "17/05/2010", "X-1"},
		{22345678, "A2", "Cici", "P", 40315.0, ""}, // NISN angka (nol depan hilang), tanggal serial Excel
		{"0033333333", "A3", "Dodi", "L", "2010-01-02", ""},
		{"0044444444", "2026001", "Eka", "P", "", ""},  // NIS duplikat
		{"123", "A5", "Fani", "P", "", ""},             // NISN salah
		{"0066666666", "A6", "Gita", "P", "", "XII-9"}, // kelas tidak ada
		{"", "", "", "", "", ""},                       // baris kosong dilewati
	}
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		require.NoError(t, file.SetSheetRow(sheet, cell, &row))
	}
	var buf bytes.Buffer
	require.NoError(t, file.Write(&buf))

	report, err := f.svc.Import(context.Background(), f.actor, nil, &buf)
	require.NoError(t, err)
	assert.Equal(t, 6, report.Total)
	assert.Equal(t, 3, report.Created)
	assert.Equal(t, 3, report.Failed)

	byRow := map[int]ImportRowResult{}
	for _, r := range report.Rows {
		byRow[r.Row] = r
	}
	assert.Equal(t, "created", byRow[2].Status)
	assert.NotEmpty(t, byRow[2].InitialPassword)
	assert.Equal(t, "0022345678", byRow[3].NISN, "nol di depan NISN dikembalikan")
	assert.Equal(t, "created", byRow[3].Status)
	assert.Contains(t, byRow[5].Message, "NIS")
	assert.Contains(t, byRow[6].Message, "nisn")
	assert.Contains(t, byRow[7].Message, "XII-9")

	// Siswa baris 2 ditempatkan di X-1, tanggal serial Excel terbaca.
	var budi, cici *Student
	for _, s := range f.repo.students {
		switch s.NIS {
		case "A1":
			budi = s
		case "A2":
			cici = s
		}
	}
	require.NotNil(t, budi)
	require.NotNil(t, cici)
	assert.Equal(t, f.classX1, f.classes.placed[budi.ID])
	assert.Equal(t, "L", *budi.Gender)
	assert.Equal(t, "2010-05-17", cici.BirthDate.String())
}

func TestImport_RejectsMissingColumns(t *testing.T) {
	f := newFixture()
	file := excelize.NewFile()
	require.NoError(t, file.SetSheetRow(file.GetSheetName(0), "A1", &[]any{"nama", "kelas"}))
	require.NoError(t, file.SetSheetRow(file.GetSheetName(0), "A2", &[]any{"Budi", "X-1"}))
	var buf bytes.Buffer
	require.NoError(t, file.Write(&buf))

	_, err := f.svc.Import(context.Background(), f.actor, nil, &buf)
	requireCode(t, err, apperror.CodeBadRequest)
}

func TestTemplate(t *testing.T) {
	b, err := newFixture().svc.Template()
	require.NoError(t, err)
	file, err := excelize.OpenReader(bytes.NewReader(b))
	require.NoError(t, err)
	rows, err := file.GetRows(file.GetSheetName(0))
	require.NoError(t, err)
	assert.Equal(t, "nisn", rows[0][0])
	assert.Equal(t, "0012345678", rows[1][0])
}
