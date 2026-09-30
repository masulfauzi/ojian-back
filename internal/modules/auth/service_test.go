package auth

import (
	"context"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/USERNAME/exam-api/internal/shared/apperror"
)

const testSecret = "test-secret-yang-panjangnya-lebih-dari-32-karakter"

type mockUserFinder struct {
	mock.Mock
}

func (m *mockUserFinder) FindByEmail(ctx context.Context, email string) (*Account, error) {
	args := m.Called(ctx, email)
	acc, _ := args.Get(0).(*Account)
	return acc, args.Error(1)
}

func (m *mockUserFinder) FindByID(ctx context.Context, id uuid.UUID) (*Account, error) {
	args := m.Called(ctx, id)
	acc, _ := args.Get(0).(*Account)
	return acc, args.Error(1)
}

func (m *mockUserFinder) UpdatePassword(ctx context.Context, id uuid.UUID, hash string) error {
	return m.Called(ctx, id, hash).Error(0)
}

func newAccount(t *testing.T, password string, active bool) *Account {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	return &Account{
		ID:           uuid.New(),
		Name:         "Siswa",
		Email:        "siswa@example.com",
		PasswordHash: string(hash),
		Role:         "student",
		IsActive:     active,
		CreatedAt:    time.Now(),
	}
}

func newTestService(users UserFinder) (*Service, *TokenManager) {
	tokens := NewTokenManager(testSecret, 15*time.Minute, 24*time.Hour)
	return NewService(users, tokens, bcrypt.MinCost), tokens
}

func requireAppCode(t *testing.T, err error, code apperror.Code) *apperror.Error {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok, "error harus *apperror.Error, didapat %T (%v)", err, err)
	require.Equal(t, code, appErr.Code)
	return appErr
}

func TestLogin_Success(t *testing.T) {
	acc := newAccount(t, "rahasia123", true)
	users := &mockUserFinder{}
	users.On("FindByEmail", mock.Anything, "siswa@example.com").Return(acc, nil)
	svc, tokens := newTestService(users)

	res, err := svc.Login(context.Background(), LoginRequest{Email: " Siswa@Example.com ", Password: "rahasia123"})
	require.NoError(t, err)
	assert.Equal(t, "Bearer", res.TokenType)

	identity, err := tokens.VerifyAccessToken(res.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, acc.ID, identity.UserID)
	assert.Equal(t, "student", identity.Role)

	_, err = tokens.Parse(res.RefreshToken, TokenTypeRefresh)
	require.NoError(t, err)
	users.AssertExpectations(t)
}

func TestLogin_WrongPassword(t *testing.T) {
	acc := newAccount(t, "rahasia123", true)
	users := &mockUserFinder{}
	users.On("FindByEmail", mock.Anything, acc.Email).Return(acc, nil)
	svc, _ := newTestService(users)

	_, err := svc.Login(context.Background(), LoginRequest{Email: acc.Email, Password: "salah12345"})
	appErr := requireAppCode(t, err, apperror.CodeUnauthorized)
	assert.Equal(t, msgInvalidCredentials, appErr.Message)
}

func TestLogin_UnknownEmailUsesSameMessage(t *testing.T) {
	users := &mockUserFinder{}
	users.On("FindByEmail", mock.Anything, "tidakada@example.com").Return(nil, ErrUserNotFound)
	svc, _ := newTestService(users)

	_, err := svc.Login(context.Background(), LoginRequest{Email: "tidakada@example.com", Password: "rahasia123"})
	appErr := requireAppCode(t, err, apperror.CodeUnauthorized)
	assert.Equal(t, msgInvalidCredentials, appErr.Message)
}

func TestLogin_InactiveUser(t *testing.T) {
	acc := newAccount(t, "rahasia123", false)
	users := &mockUserFinder{}
	users.On("FindByEmail", mock.Anything, acc.Email).Return(acc, nil)
	svc, _ := newTestService(users)

	_, err := svc.Login(context.Background(), LoginRequest{Email: acc.Email, Password: "rahasia123"})
	requireAppCode(t, err, apperror.CodeUnauthorized)
}

func TestRefresh_Success(t *testing.T) {
	acc := newAccount(t, "rahasia123", true)
	users := &mockUserFinder{}
	users.On("FindByID", mock.Anything, acc.ID).Return(acc, nil)
	svc, tokens := newTestService(users)

	refresh, _, err := tokens.Generate(acc.ID, acc.Role, TokenTypeRefresh)
	require.NoError(t, err)

	res, err := svc.Refresh(context.Background(), RefreshRequest{RefreshToken: refresh})
	require.NoError(t, err)
	assert.NotEmpty(t, res.AccessToken)
	assert.NotEqual(t, refresh, res.RefreshToken)
}

func TestRefresh_WithAccessTokenRejected(t *testing.T) {
	acc := newAccount(t, "rahasia123", true)
	users := &mockUserFinder{}
	svc, tokens := newTestService(users)

	access, _, err := tokens.Generate(acc.ID, acc.Role, TokenTypeAccess)
	require.NoError(t, err)

	_, err = svc.Refresh(context.Background(), RefreshRequest{RefreshToken: access})
	requireAppCode(t, err, apperror.CodeUnauthorized)
	users.AssertNotCalled(t, "FindByID", mock.Anything, mock.Anything)
}

func TestRefresh_InactiveUserRejected(t *testing.T) {
	acc := newAccount(t, "rahasia123", false)
	users := &mockUserFinder{}
	users.On("FindByID", mock.Anything, acc.ID).Return(acc, nil)
	svc, tokens := newTestService(users)

	refresh, _, err := tokens.Generate(acc.ID, acc.Role, TokenTypeRefresh)
	require.NoError(t, err)

	_, err = svc.Refresh(context.Background(), RefreshRequest{RefreshToken: refresh})
	requireAppCode(t, err, apperror.CodeUnauthorized)
}

func TestVerifyAccessToken_RejectsRefreshToken(t *testing.T) {
	tokens := NewTokenManager(testSecret, time.Minute, time.Hour)
	refresh, _, err := tokens.Generate(uuid.New(), "admin", TokenTypeRefresh)
	require.NoError(t, err)

	_, err = tokens.VerifyAccessToken(refresh)
	assert.ErrorIs(t, err, ErrInvalidToken)
}

func TestParse_RejectsOtherAlgorithms(t *testing.T) {
	tokens := NewTokenManager(testSecret, time.Minute, time.Hour)
	claims := Claims{
		Role: "admin",
		Type: TokenTypeAccess,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
		},
	}

	hs512, err := jwt.NewWithClaims(jwt.SigningMethodHS512, claims).SignedString([]byte(testSecret))
	require.NoError(t, err)
	_, err = tokens.VerifyAccessToken(hs512)
	assert.ErrorIs(t, err, ErrInvalidToken)

	none, err := jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
	require.NoError(t, err)
	_, err = tokens.VerifyAccessToken(none)
	assert.ErrorIs(t, err, ErrInvalidToken)
}

func TestParse_RejectsExpiredAndWrongSecret(t *testing.T) {
	tokens := NewTokenManager(testSecret, time.Minute, time.Hour)
	tokens.now = func() time.Time { return time.Now().Add(-2 * time.Minute) }
	expired, _, err := tokens.Generate(uuid.New(), "admin", TokenTypeAccess)
	require.NoError(t, err)
	tokens.now = time.Now
	_, err = tokens.VerifyAccessToken(expired)
	assert.ErrorIs(t, err, ErrInvalidToken)

	other := NewTokenManager("secret-lain-yang-juga-panjangnya-lebih-dari-32", time.Minute, time.Hour)
	foreign, _, err := other.Generate(uuid.New(), "admin", TokenTypeAccess)
	require.NoError(t, err)
	_, err = tokens.VerifyAccessToken(foreign)
	assert.ErrorIs(t, err, ErrInvalidToken)
}

func TestChangePassword(t *testing.T) {
	acc := newAccount(t, "rahasia123", true)

	t.Run("password lama salah", func(t *testing.T) {
		users := &mockUserFinder{}
		users.On("FindByID", mock.Anything, acc.ID).Return(acc, nil)
		svc, _ := newTestService(users)

		err := svc.ChangePassword(context.Background(), acc.ID, ChangePasswordRequest{OldPassword: "salah12345", NewPassword: "baru123456"})
		requireAppCode(t, err, apperror.CodeBadRequest)
		users.AssertNotCalled(t, "UpdatePassword", mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("password baru sama dengan lama", func(t *testing.T) {
		svc, _ := newTestService(&mockUserFinder{})
		err := svc.ChangePassword(context.Background(), acc.ID, ChangePasswordRequest{OldPassword: "rahasia123", NewPassword: "rahasia123"})
		requireAppCode(t, err, apperror.CodeValidation)
	})

	t.Run("sukses", func(t *testing.T) {
		users := &mockUserFinder{}
		users.On("FindByID", mock.Anything, acc.ID).Return(acc, nil)
		users.On("UpdatePassword", mock.Anything, acc.ID, mock.MatchedBy(func(hash string) bool {
			return bcrypt.CompareHashAndPassword([]byte(hash), []byte("baru123456")) == nil
		})).Return(nil)
		svc, _ := newTestService(users)

		err := svc.ChangePassword(context.Background(), acc.ID, ChangePasswordRequest{OldPassword: "rahasia123", NewPassword: "baru123456"})
		require.NoError(t, err)
		users.AssertExpectations(t)
	})
}
