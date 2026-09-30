package user

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/USERNAME/exam-api/internal/shared/apperror"
	"github.com/USERNAME/exam-api/internal/shared/pagination"
)

// Service berisi logika bisnis manajemen user. Tidak mengenal Fiber maupun GORM.
type Service struct {
	repo       Repository
	bcryptCost int
}

func NewService(repo Repository, bcryptCost int) *Service {
	return &Service{repo: repo, bcryptCost: bcryptCost}
}

func (s *Service) List(ctx context.Context, q ListQuery) ([]UserResponse, pagination.Meta, error) {
	p := pagination.New(q.Page, q.Limit)
	users, total, err := s.repo.List(ctx, ListFilter{
		Search: strings.TrimSpace(q.Search),
		Role:   q.Role,
		Offset: p.Offset(),
		Limit:  p.Limit,
	})
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}

	items := make([]UserResponse, 0, len(users))
	for i := range users {
		items = append(items, toResponse(&users[i]))
	}
	return items, pagination.NewMeta(p, total), nil
}

func (s *Service) GetByID(ctx context.Context, id uuid.UUID) (*UserResponse, error) {
	u, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(u)
	return &res, nil
}

func (s *Service) Create(ctx context.Context, req CreateUserRequest) (*UserResponse, error) {
	email := NormalizeEmail(req.Email)
	if err := s.ensureEmailAvailable(ctx, email, uuid.Nil); err != nil {
		return nil, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), s.bcryptCost)
	if err != nil {
		return nil, apperror.Internal(err)
	}

	u := &User{
		Name:         strings.TrimSpace(req.Name),
		Email:        email,
		PasswordHash: string(hash),
		Role:         req.Role,
		IsActive:     true,
	}
	if err := s.repo.Create(ctx, u); err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(u)
	return &res, nil
}

func (s *Service) Update(ctx context.Context, id uuid.UUID, req UpdateUserRequest) (*UserResponse, error) {
	u, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, mapRepoError(err)
	}

	email := NormalizeEmail(req.Email)
	if email != u.Email {
		if err := s.ensureEmailAvailable(ctx, email, u.ID); err != nil {
			return nil, err
		}
	}

	u.Name = strings.TrimSpace(req.Name)
	u.Email = email
	u.Role = req.Role
	if req.IsActive != nil {
		u.IsActive = *req.IsActive
	}
	if err := s.repo.Update(ctx, u); err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(u)
	return &res, nil
}

// Delete melakukan soft delete. actorID adalah admin yang melakukan aksi; admin tidak boleh
// menghapus akunnya sendiri.
func (s *Service) Delete(ctx context.Context, actorID, id uuid.UUID) error {
	if actorID == id {
		return apperror.BadRequest("Anda tidak dapat menghapus akun Anda sendiri")
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return mapRepoError(err)
	}
	return nil
}

func (s *Service) ensureEmailAvailable(ctx context.Context, email string, excludeID uuid.UUID) error {
	exists, err := s.repo.EmailExists(ctx, email, excludeID)
	if err != nil {
		return apperror.Internal(err)
	}
	if exists {
		return apperror.Conflict("Email sudah digunakan")
	}
	return nil
}

// NormalizeEmail membuang spasi dan mengubah email menjadi huruf kecil.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func mapRepoError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("User tidak ditemukan")
	case errors.Is(err, ErrEmailTaken):
		return apperror.Conflict("Email sudah digunakan")
	default:
		return apperror.Internal(err)
	}
}
