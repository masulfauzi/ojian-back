package user

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/USERNAME/exam-api/internal/shared/apperror"
)

// fakeRepo adalah Repository in-memory untuk unit test (tanpa database).
type fakeRepo struct {
	users map[uuid.UUID]*User
}

func newFakeRepo(users ...*User) *fakeRepo {
	r := &fakeRepo{users: map[uuid.UUID]*User{}}
	for _, u := range users {
		r.users[u.ID] = u
	}
	return r
}

func (r *fakeRepo) Create(_ context.Context, u *User) error {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	cp := *u
	r.users[u.ID] = &cp
	return nil
}

func (r *fakeRepo) FindByID(_ context.Context, id uuid.UUID) (*User, error) {
	u, ok := r.users[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (r *fakeRepo) FindByEmail(_ context.Context, email string) (*User, error) {
	for _, u := range r.users {
		if u.Email == email {
			cp := *u
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) EmailExists(_ context.Context, email string, excludeID uuid.UUID) (bool, error) {
	for _, u := range r.users {
		if u.Email == email && u.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) List(_ context.Context, f ListFilter) ([]User, int64, error) {
	var out []User
	for _, u := range r.users {
		if f.Role == "" || u.Role == f.Role {
			out = append(out, *u)
		}
	}
	total := int64(len(out))
	if f.Offset >= len(out) {
		return []User{}, total, nil
	}
	end := min(f.Offset+f.Limit, len(out))
	return out[f.Offset:end], total, nil
}

func (r *fakeRepo) Update(_ context.Context, u *User) error {
	if _, ok := r.users[u.ID]; !ok {
		return ErrNotFound
	}
	cp := *u
	r.users[u.ID] = &cp
	return nil
}

func (r *fakeRepo) UpdatePassword(_ context.Context, id uuid.UUID, hash string) error {
	u, ok := r.users[id]
	if !ok {
		return ErrNotFound
	}
	u.PasswordHash = hash
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, id uuid.UUID) error {
	if _, ok := r.users[id]; !ok {
		return ErrNotFound
	}
	delete(r.users, id)
	return nil
}

func assertAppErrorCode(t *testing.T, err error, code apperror.Code) {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok, "error harus bertipe *apperror.Error, didapat %T", err)
	assert.Equal(t, code, appErr.Code)
}

func TestCreate_NormalizesEmailAndHashesPassword(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, bcrypt.MinCost)

	res, err := svc.Create(context.Background(), CreateUserRequest{
		Name: "  Siti  ", Email: "  Siti@Example.COM ", Password: "rahasia123", Role: RoleStudent,
	})
	require.NoError(t, err)
	assert.Equal(t, "siti@example.com", res.Email)
	assert.Equal(t, "Siti", res.Name)
	assert.True(t, res.IsActive)

	stored := repo.users[res.ID]
	require.NotNil(t, stored)
	assert.NotEqual(t, "rahasia123", stored.PasswordHash)
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(stored.PasswordHash), []byte("rahasia123")))
}

func TestCreate_DuplicateEmail(t *testing.T) {
	existing := &User{ID: uuid.New(), Email: "budi@example.com", Role: RoleTeacher, IsActive: true}
	svc := NewService(newFakeRepo(existing), bcrypt.MinCost)

	_, err := svc.Create(context.Background(), CreateUserRequest{
		Name: "Budi", Email: "BUDI@example.com", Password: "rahasia123", Role: RoleStudent,
	})
	assertAppErrorCode(t, err, apperror.CodeConflict)
	assert.Equal(t, 409, mustAppErr(t, err).HTTPStatus())
}

func TestUpdate_DuplicateEmail(t *testing.T) {
	a := &User{ID: uuid.New(), Email: "a@example.com", Role: RoleStudent, IsActive: true}
	b := &User{ID: uuid.New(), Email: "b@example.com", Role: RoleStudent, IsActive: true}
	svc := NewService(newFakeRepo(a, b), bcrypt.MinCost)

	active := true
	_, err := svc.Update(context.Background(), b.ID, UpdateUserRequest{
		Name: "B", Email: "A@example.com", Role: RoleStudent, IsActive: &active,
	})
	assertAppErrorCode(t, err, apperror.CodeConflict)
}

func TestUpdate_ChangesFields(t *testing.T) {
	u := &User{ID: uuid.New(), Name: "Lama", Email: "lama@example.com", Role: RoleStudent, IsActive: true}
	repo := newFakeRepo(u)
	svc := NewService(repo, bcrypt.MinCost)

	inactive := false
	res, err := svc.Update(context.Background(), u.ID, UpdateUserRequest{
		Name: "Baru", Email: "Baru@Example.com", Role: RoleTeacher, IsActive: &inactive,
	})
	require.NoError(t, err)
	assert.Equal(t, "Baru", res.Name)
	assert.Equal(t, "baru@example.com", res.Email)
	assert.Equal(t, RoleTeacher, res.Role)
	assert.False(t, res.IsActive)
	assert.False(t, repo.users[u.ID].IsActive)
}

func TestDelete_AdminCannotDeleteSelf(t *testing.T) {
	admin := &User{ID: uuid.New(), Email: "admin@example.com", Role: RoleAdmin, IsActive: true}
	repo := newFakeRepo(admin)
	svc := NewService(repo, bcrypt.MinCost)

	err := svc.Delete(context.Background(), admin.ID, admin.ID)
	assertAppErrorCode(t, err, apperror.CodeBadRequest)
	assert.Contains(t, repo.users, admin.ID, "akun admin tidak boleh terhapus")
}

func TestDelete_OtherUser(t *testing.T) {
	admin := &User{ID: uuid.New(), Role: RoleAdmin}
	student := &User{ID: uuid.New(), Role: RoleStudent}
	repo := newFakeRepo(admin, student)
	svc := NewService(repo, bcrypt.MinCost)

	require.NoError(t, svc.Delete(context.Background(), admin.ID, student.ID))
	assert.NotContains(t, repo.users, student.ID)
}

func TestNotFound(t *testing.T) {
	svc := NewService(newFakeRepo(), bcrypt.MinCost)
	admin := uuid.New()

	_, err := svc.GetByID(context.Background(), uuid.New())
	assertAppErrorCode(t, err, apperror.CodeNotFound)

	err = svc.Delete(context.Background(), admin, uuid.New())
	assertAppErrorCode(t, err, apperror.CodeNotFound)
}

func TestList_PaginationMeta(t *testing.T) {
	repo := newFakeRepo()
	for range 25 {
		_ = repo.Create(context.Background(), &User{Role: RoleStudent})
	}
	svc := NewService(repo, bcrypt.MinCost)

	items, meta, err := svc.List(context.Background(), ListQuery{Page: 3, Limit: 10})
	require.NoError(t, err)
	assert.Len(t, items, 5)
	assert.Equal(t, int64(25), meta.Total)
	assert.Equal(t, 3, meta.TotalPages)

	// limit melebihi batas dipotong menjadi 100
	_, meta, err = svc.List(context.Background(), ListQuery{Page: 1, Limit: 1000})
	require.NoError(t, err)
	assert.Equal(t, 100, meta.Limit)
}

func mustAppErr(t *testing.T, err error) *apperror.Error {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok)
	return appErr
}
