package auth

import (
	"github.com/gofiber/fiber/v2"

	"github.com/USERNAME/exam-api/internal/shared/middleware"
	"github.com/USERNAME/exam-api/internal/shared/response"
	"github.com/USERNAME/exam-api/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul auth.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// Login godoc
//
//	@Summary		Login
//	@Description	Login dengan email dan password. Dibatasi 10 percobaan per menit per IP.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		LoginRequest	true	"Kredensial"
//	@Success		200		{object}	response.SuccessBody{data=TokenResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		429		{object}	response.ErrorBody
//	@Router			/auth/login [post]
func (h *Handler) Login(c *fiber.Ctx) error {
	var req LoginRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Login(c.UserContext(), req)
	if err != nil {
		return err
	}
	return response.OK(c, "Login berhasil", res)
}

// Refresh godoc
//
//	@Summary		Refresh token
//	@Description	Menukar refresh token dengan pasangan access token dan refresh token baru.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		RefreshRequest	true	"Refresh token"
//	@Success		200		{object}	response.SuccessBody{data=TokenResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Router			/auth/refresh [post]
func (h *Handler) Refresh(c *fiber.Ctx) error {
	var req RefreshRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Refresh(c.UserContext(), req)
	if err != nil {
		return err
	}
	return response.OK(c, "Token berhasil diperbarui", res)
}

// Me godoc
//
//	@Summary	Data user yang sedang login
//	@Tags		Auth
//	@Produce	json
//	@Security	BearerAuth
//	@Success	200	{object}	response.SuccessBody{data=MeResponse}
//	@Failure	401	{object}	response.ErrorBody
//	@Router		/auth/me [get]
func (h *Handler) Me(c *fiber.Ctx) error {
	identity, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	res, err := h.service.Me(c.UserContext(), identity.UserID)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// ChangePassword godoc
//
//	@Summary		Ganti password
//	@Description	Mengganti password user yang sedang login. Wajib menyertakan password lama.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		ChangePasswordRequest	true	"Password lama dan baru"
//	@Success		200		{object}	response.SuccessBody
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Router			/auth/change-password [post]
func (h *Handler) ChangePassword(c *fiber.Ctx) error {
	identity, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req ChangePasswordRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	if err := h.service.ChangePassword(c.UserContext(), identity.UserID, req); err != nil {
		return err
	}
	return response.OK(c, "Password berhasil diubah", nil)
}
