package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// DefaultImpersonationTTL adalah umur token impersonasi bila tidak dikonfigurasi.
const DefaultImpersonationTTL = 30 * time.Minute

// ImpersonationSession adalah sesi impersonasi yang tercatat di audit log (entri mulai).
type ImpersonationSession struct {
	ID             uuid.UUID
	SchoolID       uuid.UUID
	UserID         uuid.UUID
	ImpersonatorID uuid.UUID
	Ended          bool
}

// ErrSessionNotFound dikembalikan ImpersonationSessions bila sesi tidak ada.
var ErrSessionNotFound = errors.New("sesi impersonasi tidak ditemukan")

// ImpersonationSessions membaca sesi impersonasi dari audit log (modul audit, lewat adapter).
type ImpersonationSessions interface {
	Session(ctx context.Context, id uuid.UUID) (*ImpersonationSession, error)
}

// UseAudit memasang pencatat audit dan pembaca sesi impersonasi. ttl <= 0 memakai default 30 menit.
func (s *Service) UseAudit(rec audit.Recorder, sessions ImpersonationSessions, ttl time.Duration) {
	s.audit = audit.OrNop(rec)
	s.sessions = sessions
	if ttl > 0 {
		s.impersonationTTL = ttl
	}
}

// Impersonate menerbitkan access token berumur pendek (tanpa refresh token) agar super admin
// platform dapat bertindak sebagai admin sekolah. Token memuat claim imp; setiap tulis selama sesi
// dicatat di audit log dan beberapa aksi ditolak (lihat middleware.Guard).
func (s *Service) Impersonate(ctx context.Context, actor identity.Identity, req ImpersonateRequest) (*ImpersonationResponse, error) {
	if actor.IsImpersonated() {
		return nil, apperror.ImpersonationForbidden("Tidak dapat memulai impersonasi dari sesi impersonasi")
	}
	if !actor.IsPlatform() || !actor.IsSuperAdmin() {
		return nil, apperror.Forbidden("Hanya super admin platform yang dapat melakukan impersonasi")
	}
	reason := strings.TrimSpace(req.Reason)
	if len([]rune(reason)) < 5 {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "reason", Message: "wajib diisi (minimal 5 karakter)"}})
	}
	account, err := s.users.FindByID(ctx, req.UserID)
	if errors.Is(err, ErrUserNotFound) || (err == nil && (account.SchoolID == nil || *account.SchoolID != req.SchoolID)) {
		return nil, apperror.NotFound("Pengguna tidak ditemukan di sekolah ini")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !account.IsActive {
		return nil, apperror.Conflict("Akun pengguna tidak aktif")
	}
	school, err := s.schools.FindByID(ctx, req.SchoolID)
	if errors.Is(err, ErrSchoolNotFound) {
		return nil, apperror.NotFound("Sekolah tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !school.IsActive {
		return nil, apperror.Conflict("Sekolah tidak aktif")
	}
	roles, err := s.users.Roles(ctx, account.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	var role *AccountRole
	for i := range roles {
		if roles[i].IsActive && roles[i].Code == identity.RoleSchoolAdmin {
			role = &roles[i]
			break
		}
	}
	if role == nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "user_id", Message: "pengguna bukan admin sekolah aktif"}})
	}

	token, sessionID, exp, err := s.tokens.GenerateImpersonation(account.ID, account.SchoolID, role.ID, actor.UserID,
		s.impersonationTTL)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if err := s.audit.Record(ctx, audit.Entry{SchoolID: audit.School(school.ID), Action: middleware.AuditActionImpStart,
		EntityType: middleware.AuditEntityImpersonation, EntityID: sessionID.String(),
		Changes: map[string]any{"user_id": account.ID, "user_name": account.Name, "reason": reason,
			"expires_at": exp.UTC()}}); err != nil {
		return nil, apperror.Internal(err)
	}
	return &ImpersonationResponse{
		AccessToken: token, AccessTokenExpiresAt: exp, TokenType: "Bearer", SessionID: sessionID,
		School: SchoolBrief{ID: school.ID, Code: school.Code, Name: school.Name},
		User:   ImpersonatedUser{ID: account.ID, Name: account.Name, Username: account.Username},
		Role:   toRoleResponse(*role),
	}, nil
}

// StopImpersonation menghentikan sesi impersonasi: dipanggil dengan token impersonasi itu sendiri,
// atau oleh super admin platform dengan session_id. Token sesi yang dihentikan langsung ditolak
// guard walau belum kedaluwarsa. Idempoten.
func (s *Service) StopImpersonation(ctx context.Context, actor identity.Identity, req StopImpersonationRequest) (*StopImpersonationResponse, error) {
	var sessionID uuid.UUID
	switch {
	case actor.IsImpersonated() && actor.ImpersonationID != nil:
		sessionID = *actor.ImpersonationID
	case actor.IsPlatform() && actor.IsSuperAdmin():
		if req.SessionID == nil || *req.SessionID == uuid.Nil {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "session_id", Message: "wajib diisi"}})
		}
		sessionID = *req.SessionID
	default:
		return nil, apperror.Forbidden("Tidak ada sesi impersonasi yang dapat dihentikan")
	}
	if s.sessions == nil {
		return nil, apperror.Internal(errors.New("pembaca sesi impersonasi belum dipasang"))
	}
	sess, err := s.sessions.Session(ctx, sessionID)
	if errors.Is(err, ErrSessionNotFound) {
		return nil, apperror.NotFound("Sesi impersonasi tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !sess.Ended {
		if err := s.audit.Record(ctx, audit.Entry{SchoolID: audit.School(sess.SchoolID), Action: middleware.AuditActionImpStop,
			EntityType: middleware.AuditEntityImpersonation, EntityID: sessionID.String(),
			Changes: map[string]any{"user_id": sess.UserID, "impersonator_user_id": sess.ImpersonatorID}}); err != nil {
			return nil, apperror.Internal(err)
		}
	}
	return &StopImpersonationResponse{SessionID: sessionID, AlreadyEnded: sess.Ended}, nil
}
