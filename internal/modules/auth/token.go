package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type TokenType string

const (
	TokenTypeAccess  TokenType = "access"
	TokenTypeRefresh TokenType = "refresh"
)

var ErrInvalidToken = errors.New("token tidak valid")

// Claims: sub (user id), sid (school id, kosong untuk user platform), rid (role aktif),
// typ (access/refresh), imp (pengguna platform yang menyamar; hanya pada access token impersonasi),
// jti, exp, iat.
type Claims struct {
	SchoolID     string    `json:"sid,omitempty"`
	RoleID       string    `json:"rid"`
	Type         TokenType `json:"typ"`
	Impersonator string    `json:"imp,omitempty"`
	jwt.RegisteredClaims
}

// Identity mengubah claims menjadi identitas (tanpa RoleCode). Claims sudah divalidasi Parse.
func (c *Claims) Identity() identity.Identity {
	id := identity.Identity{
		UserID: uuid.MustParse(c.Subject),
		RoleID: uuid.MustParse(c.RoleID),
	}
	if c.SchoolID != "" {
		sid := uuid.MustParse(c.SchoolID)
		id.SchoolID = &sid
	}
	if c.Impersonator != "" {
		imp := uuid.MustParse(c.Impersonator)
		id.ImpersonatorID = &imp
		if session, err := uuid.Parse(c.ID); err == nil {
			id.ImpersonationID = &session
		}
	}
	return id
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

// Generate membuat token bertipe typ untuk user dengan role aktif roleID.
func (m *TokenManager) Generate(userID uuid.UUID, schoolID *uuid.UUID, roleID uuid.UUID, typ TokenType) (string, time.Time, error) {
	ttl := m.accessTTL
	if typ == TokenTypeRefresh {
		ttl = m.refreshTTL
	}
	signed, _, exp, err := m.sign(userID, schoolID, roleID, typ, nil, ttl)
	return signed, exp, err
}

// GenerateImpersonation membuat access token berumur pendek untuk pengguna platform impersonator
// yang menyamar sebagai userID. Tidak ada pasangan refresh token; sesi berakhir saat token
// kedaluwarsa atau dihentikan. sessionID (jti) dipakai untuk mencatat dan menghentikan sesi.
func (m *TokenManager) GenerateImpersonation(userID uuid.UUID, schoolID *uuid.UUID, roleID, impersonator uuid.UUID,
	ttl time.Duration) (token string, sessionID uuid.UUID, exp time.Time, err error) {
	return m.sign(userID, schoolID, roleID, TokenTypeAccess, &impersonator, ttl)
}

func (m *TokenManager) sign(userID uuid.UUID, schoolID *uuid.UUID, roleID uuid.UUID, typ TokenType,
	impersonator *uuid.UUID, ttl time.Duration) (string, uuid.UUID, time.Time, error) {
	now := m.now()
	exp := now.Add(ttl)
	// ID unik agar dua token yang dibuat pada detik yang sama tetap berbeda.
	jti := uuid.New()
	claims := Claims{
		RoleID: roleID.String(),
		Type:   typ,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			ID:        jti.String(),
		},
	}
	if schoolID != nil {
		claims.SchoolID = schoolID.String()
	}
	if impersonator != nil {
		claims.Impersonator = impersonator.String()
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.secret)
	if err != nil {
		return "", uuid.Nil, time.Time{}, fmt.Errorf("menandatangani token: %w", err)
	}
	return signed, jti, exp, nil
}

// Parse memverifikasi token dan memastikan tipenya sesuai expected.
// Hanya HS256 yang diterima; exp dan iat wajib ada; sub, rid (dan sid bila ada) harus UUID.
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
		return nil, fmt.Errorf("%w: sub bukan UUID", ErrInvalidToken)
	}
	if _, err := uuid.Parse(claims.RoleID); err != nil {
		return nil, fmt.Errorf("%w: rid bukan UUID", ErrInvalidToken)
	}
	if claims.SchoolID != "" {
		if _, err := uuid.Parse(claims.SchoolID); err != nil {
			return nil, fmt.Errorf("%w: sid bukan UUID", ErrInvalidToken)
		}
	}
	if claims.Impersonator != "" {
		// Impersonasi hanya lewat access token: refresh token ber-imp tidak pernah diterbitkan dan
		// selalu ditolak sehingga sesi impersonasi tidak dapat diperpanjang.
		if claims.Type != TokenTypeAccess {
			return nil, fmt.Errorf("%w: refresh token impersonasi tidak diizinkan", ErrInvalidToken)
		}
		if _, err := uuid.Parse(claims.Impersonator); err != nil {
			return nil, fmt.Errorf("%w: imp bukan UUID", ErrInvalidToken)
		}
		if _, err := uuid.Parse(claims.ID); err != nil {
			return nil, fmt.Errorf("%w: jti token impersonasi bukan UUID", ErrInvalidToken)
		}
		if claims.SchoolID == "" {
			return nil, fmt.Errorf("%w: token impersonasi tanpa sekolah", ErrInvalidToken)
		}
	}
	return claims, nil
}

// VerifyAccessToken memenuhi middleware.AccessTokenVerifier. Refresh token ditolak.
func (m *TokenManager) VerifyAccessToken(tokenString string) (identity.Identity, error) {
	claims, err := m.Parse(tokenString, TokenTypeAccess)
	if err != nil {
		return identity.Identity{}, err
	}
	return claims.Identity(), nil
}
