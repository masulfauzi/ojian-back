package auth

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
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
//	@Description	Kolom login berisi email (admin) atau username unik global: NISN untuk siswa, NIP/nama login untuk guru. Token memakai role default. Dibatasi 10 percobaan per menit per IP.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		LoginRequest	true	"Kredensial"
//	@Success		200		{object}	response.SuccessBody{data=AuthResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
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

// CheckNPSN godoc
//
//	@Summary		Cek NPSN
//	@Description	Memeriksa apakah NPSN sudah didaftarkan. Dipakai form registrasi sekolah sebelum submit. Dibatasi 30 permintaan per menit per IP.
//	@Tags			Registrasi Sekolah
//	@Produce		json
//	@Param			npsn	path		string	true	"NPSN (8 digit)"
//	@Success		200		{object}	response.SuccessBody{data=NPSNCheckResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		429		{object}	response.ErrorBody
//	@Router			/auth/register-school/npsn/{npsn} [get]
func (h *Handler) CheckNPSN(c *fiber.Ctx) error {
	res, err := h.service.CheckNPSN(c.UserContext(), c.Params("npsn"))
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// RegisterSchool godoc
//
//	@Summary		Registrasi sekolah
//	@Description	Mendaftarkan sekolah baru beserta akun admin sekolahnya. Satu NPSN hanya dapat didaftarkan sekali. Sekolah langsung aktif dan response berisi token login admin sekolah. Dibatasi 5 permintaan per jam per IP.
//	@Tags			Registrasi Sekolah
//	@Accept			json
//	@Produce		json
//	@Param			body	body		RegisterSchoolRequest	true	"Data sekolah dan admin"
//	@Success		201		{object}	response.SuccessBody{data=AuthResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Failure		429		{object}	response.ErrorBody
//	@Router			/auth/register-school [post]
func (h *Handler) RegisterSchool(c *fiber.Ctx) error {
	var req RegisterSchoolRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.RegisterSchool(c.UserContext(), req)
	if err != nil {
		return err
	}
	return response.Created(c, "Registrasi sekolah berhasil", res)
}

// Refresh godoc
//
//	@Summary		Refresh token
//	@Description	Menukar refresh token dengan pasangan token baru. Role aktif dipertahankan selama masih valid; bila tidak, jatuh ke role default dan role_changed = true. Token impersonasi tidak punya refresh token sehingga sesi impersonasi tidak dapat diperpanjang.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		RefreshRequest	true	"Refresh token"
//	@Success		200		{object}	response.SuccessBody{data=AuthResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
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

// SwitchRole godoc
//
//	@Summary		Ganti role aktif
//	@Description	Mengganti role aktif ke role lain milik user dan mengembalikan pasangan token baru. Ditolak selama impersonasi (403 IMPERSONATION_FORBIDDEN).
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		SwitchRoleRequest	true	"Role tujuan"
//	@Success		200		{object}	response.SuccessBody{data=AuthResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/auth/switch-role [post]
func (h *Handler) SwitchRole(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req SwitchRoleRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.SwitchRole(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Role berhasil diganti", res)
}

// Me godoc
//
//	@Summary	Data user yang sedang login
//	@Tags		Auth
//	@Produce	json
//	@Security	BearerAuth
//	@Success	200	{object}	response.SuccessBody{data=SessionResponse}
//	@Failure	401	{object}	response.ErrorBody
//	@Router		/auth/me [get]
func (h *Handler) Me(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	res, err := h.service.Me(c.UserContext(), actor)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Menus godoc
//
//	@Summary		Menu sidebar role aktif
//	@Description	Pohon menu yang boleh dilihat role aktif. Grup tampil bila ada anak yang boleh dilihat. Setiap menu membawa product dan locked (produk belum aktif/kedaluwarsa untuk sekolah: halaman read-only, tampilkan gembok + tombol Aktifkan).
//	@Tags			Auth
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.SuccessBody{data=[]SidebarMenu}
//	@Failure		401	{object}	response.ErrorBody
//	@Router			/auth/menus [get]
func (h *Handler) Menus(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	res, err := h.service.Menus(c.UserContext(), actor)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Permissions godoc
//
//	@Summary		Hak akses role aktif
//	@Description	Hak akses role aktif per kode menu (untuk menampilkan/menyembunyikan tombol di frontend). Menu yang tidak ada berarti tidak punya akses.
//	@Tags			Auth
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.SuccessBody{data=map[string]Permission}
//	@Failure		401	{object}	response.ErrorBody
//	@Router			/auth/permissions [get]
func (h *Handler) Permissions(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	res, err := h.service.Permissions(c.UserContext(), actor)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// ChangePassword godoc
//
//	@Summary		Ganti password
//	@Description	Mengganti password user yang sedang login (wajib password lama) dan mematikan flag must_change_password. Ditolak selama impersonasi (403 IMPERSONATION_FORBIDDEN).
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		ChangePasswordRequest	true	"Password lama dan baru"
//	@Success		200		{object}	response.SuccessBody
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/auth/change-password [post]
func (h *Handler) ChangePassword(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req ChangePasswordRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	if err := h.service.ChangePassword(c.UserContext(), actor, req); err != nil {
		return err
	}
	return response.OK(c, "Password berhasil diubah", nil)
}

// Impersonate godoc
//
//	@Summary		Mulai impersonasi admin sekolah
//	@Description	Super admin platform menyamar sebagai admin sekolah (user_id harus ber-role school_admin aktif di school_id). Mengembalikan access token berumur pendek (bawaan 30 menit) TANPA refresh token; claim imp berisi ID pengguna platform. Selama impersonasi: setiap request tulis dicatat di audit log (impersonator_user_id), resource /platform/* ditolak, ganti password dan ganti role ditolak (403 IMPERSONATION_FORBIDDEN). Alasan wajib dan dicatat (impersonation.start).
//	@Tags			Platform: Impersonasi
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		ImpersonateRequest	true	"Sekolah, admin sekolah, dan alasan"
//	@Success		201		{object}	response.SuccessBody{data=ImpersonationResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/platform/impersonate [post]
func (h *Handler) Impersonate(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req ImpersonateRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Impersonate(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Impersonasi dimulai", res)
}

// StopImpersonation godoc
//
//	@Summary		Hentikan impersonasi
//	@Description	Dengan token impersonasi: menghentikan sesi token itu (body boleh kosong). Dengan token super admin platform: menghentikan sesi session_id. Token sesi yang dihentikan langsung ditolak (401) walau belum kedaluwarsa. Dicatat sebagai impersonation.stop; idempoten.
//	@Tags			Platform: Impersonasi
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		StopImpersonationRequest	false	"Sesi (hanya untuk token platform)"
//	@Success		200		{object}	response.SuccessBody{data=StopImpersonationResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Router			/platform/impersonate/stop [post]
func (h *Handler) StopImpersonation(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req StopImpersonationRequest
	if len(c.Body()) > 0 {
		if err := h.validate.BindBody(c, &req); err != nil {
			return err
		}
	}
	res, err := h.service.StopImpersonation(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Impersonasi dihentikan", res)
}
