package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/USERNAME/exam-api/internal/shared/middleware"
)

type TokenType string

const (
	TokenTypeAccess  TokenType = "access"
	TokenTypeRefresh TokenType = "refresh"
)

var ErrInvalidToken = errors.New("token tidak valid")

// Claims: sub (user id), role, typ (access/refresh), exp, iat.
type Claims struct {
	Role string    `json:"role"`
	Type TokenType `json:"typ"`
	jwt.RegisteredClaims
}

// TokenManager membuat dan memverifikasi JWT HS256.
type TokenManager struct {
	secret     []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
	now        func() time.Time
}

func NewTokenManager(secret string, accessTTL, refreshTTL time.Duration) *TokenManager {
	return &TokenManager{
		secret:     []byte(secret),
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
		now:        time.Now,
	}
}

// Generate membuat token bertipe typ dan mengembalikan token beserta waktu kedaluwarsanya.
func (m *TokenManager) Generate(userID uuid.UUID, role string, typ TokenType) (string, time.Time, error) {
	ttl := m.accessTTL
	if typ == TokenTypeRefresh {
		ttl = m.refreshTTL
	}
	now := m.now()
	exp := now.Add(ttl)
	claims := Claims{
		Role: role,
		Type: typ,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			// ID unik agar dua token yang dibuat pada detik yang sama tetap berbeda.
			ID: uuid.NewString(),
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("menandatangani token: %w", err)
	}
	return signed, exp, nil
}

// Parse memverifikasi token dan memastikan tipenya sesuai expected.
// Hanya HS256 yang diterima; exp dan iat wajib ada.
func (m *TokenManager) Parse(tokenString string, expected TokenType) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(tokenString, claims,
		func(*jwt.Token) (any, error) { return m.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithTimeFunc(m.now),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	if claims.Type != expected {
		return nil, fmt.Errorf("%w: tipe token %q, seharusnya %q", ErrInvalidToken, claims.Type, expected)
	}
	if _, err := uuid.Parse(claims.Subject); err != nil {
		return nil, fmt.Errorf("%w: subject bukan UUID", ErrInvalidToken)
	}
	return claims, nil
}

// VerifyAccessToken memenuhi middleware.AccessTokenVerifier. Refresh token ditolak.
func (m *TokenManager) VerifyAccessToken(tokenString string) (middleware.Identity, error) {
	claims, err := m.Parse(tokenString, TokenTypeAccess)
	if err != nil {
		return middleware.Identity{}, err
	}
	return middleware.Identity{UserID: uuid.MustParse(claims.Subject), Role: claims.Role}, nil
}
