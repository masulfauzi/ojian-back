package user

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/USERNAME/exam-api/internal/shared/apperror"
	"github.com/USERNAME/exam-api/internal/shared/middleware"
	"github.com/USERNAME/exam-api/internal/shared/pagination"
	"github.com/USERNAME/exam-api/internal/shared/response"
	"github.com/USERNAME/exam-api/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul user.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// List godoc
//
//	@Summary		Daftar user
//	@Description	List user dengan paginasi, pencarian nama/email (case-insensitive), dan filter role. Khusus admin.
//	@Tags			Users
//	@Produce		json
//	@Security		BearerAuth
//	@Param			page	query		int		false	"Nomor halaman"				default(1)	minimum(1)
//	@Param			limit	query		int		false	"Jumlah per halaman (maks 100)"	default(10)	minimum(1)	maximum(100)
//	@Param			search	query		string	false	"Cari berdasarkan nama atau email"
//	@Param			role	query		string	false	"Filter role"	Enums(admin, teacher, student)
//	@Success		200		{object}	response.SuccessBody{data=[]UserResponse,meta=pagination.Meta}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/users [get]
func (h *Handler) List(c *fiber.Ctx) error {
	role := strings.TrimSpace(c.Query("role"))
	if role != "" && !IsValidRole(role) {
		return apperror.Validation([]apperror.FieldError{
			{Field: "role", Message: "harus salah satu dari: admin, teacher, student"},
		})
	}
	p := pagination.FromQuery(c)

	items, meta, err := h.service.List(c.UserContext(), ListQuery{
		Page:   p.Page,
		Limit:  p.Limit,
		Search: c.Query("search"),
		Role:   role,
	})
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

// Get godoc
//
//	@Summary	Detail user
//	@Tags		Users
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id	path		string	true	"User ID (UUID)"
//	@Success	200	{object}	response.SuccessBody{data=UserResponse}
//	@Failure	400	{object}	response.ErrorBody
//	@Failure	401	{object}	response.ErrorBody
//	@Failure	403	{object}	response.ErrorBody
//	@Failure	404	{object}	response.ErrorBody
//	@Router		/users/{id} [get]
func (h *Handler) Get(c *fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	res, err := h.service.GetByID(c.UserContext(), id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Create godoc
//
//	@Summary		Buat user baru
//	@Description	Admin menentukan role dan password awal. Email dinormalisasi ke huruf kecil.
//	@Tags			Users
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		CreateUserRequest	true	"Data user"
//	@Success		201		{object}	response.SuccessBody{data=UserResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/users [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	var req CreateUserRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), req)
	if err != nil {
		return err
	}
	return response.Created(c, "User berhasil dibuat", res)
}

// Update godoc
//
//	@Summary	Ubah user
//	@Tags		Users
//	@Accept		json
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id		path		string				true	"User ID (UUID)"
//	@Param		body	body		UpdateUserRequest	true	"Data user"
//	@Success	200		{object}	response.SuccessBody{data=UserResponse}
//	@Failure	400		{object}	response.ErrorBody
//	@Failure	401		{object}	response.ErrorBody
//	@Failure	403		{object}	response.ErrorBody
//	@Failure	404		{object}	response.ErrorBody
//	@Failure	409		{object}	response.ErrorBody
//	@Router		/users/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	var req UpdateUserRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "User berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus user (soft delete)
//	@Description	Admin tidak dapat menghapus akunnya sendiri.
//	@Tags			Users
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"User ID (UUID)"
//	@Success		200	{object}	response.SuccessBody
//	@Failure		400	{object}	response.ErrorBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/users/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor.UserID, id); err != nil {
		return err
	}
	return response.OK(c, "User berhasil dihapus", nil)
}

func parseID(c *fiber.Ctx) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return uuid.Nil, apperror.BadRequest("ID tidak valid")
	}
	return id, nil
}
