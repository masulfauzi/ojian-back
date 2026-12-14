package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/modules/auditlog"
	"github.com/masulfauzi/ojian-back/internal/modules/auth"
)

// Adapter audit log dan sesi impersonasi.

// impersonationSessions memenuhi auth.ImpersonationSessions dan middleware.ImpersonationSessions.
type impersonationSessions struct {
	audit *auditlog.Service
}

func (a impersonationSessions) Session(ctx context.Context, id uuid.UUID) (*auth.ImpersonationSession, error) {
	s, err := a.audit.Session(ctx, id)
	if auditlog.IsNotFound(err) {
		return nil, auth.ErrSessionNotFound
	}
	if err != nil {
		return nil, err
	}
	return &auth.ImpersonationSession{ID: s.ID, SchoolID: s.SchoolID, UserID: s.UserID,
		ImpersonatorID: s.ImpersonatorID, Ended: s.Ended}, nil
}

func (a impersonationSessions) Ended(ctx context.Context, id uuid.UUID) (bool, error) {
	return a.audit.SessionEnded(ctx, id)
}
