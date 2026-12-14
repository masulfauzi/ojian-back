package role

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul role.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// List godoc
//
//	@Summary		Daftar role
//	@Description	User platform melihat semua role (atau role sistem + sekolah tertentu dengan school_id); user sekolah melihat role sistem dan role kustom sekolahnya. Izin: roles.view.
//	@Tags			Roles
//	@Produce		json
//	@Security		BearerAuth
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Param			search		query		string	false	"Cari nama atau kode"
//	@Param			school_id	query		string	false	"Filter sekolah (khusus pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=[]RoleResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/roles [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q := ListQuery{Search: c.Query("search")}
	if raw := c.Query("school_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "school_id", Message: "harus berupa UUID yang valid"}})
		}
		q.SchoolID = &id
	}
	p := pagination.FromQuery(c)
	q.Page, q.Limit = p.Page, p.Limit

	items, meta, err := h.service.List(c.UserContext(), actor, q)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

// Get godoc
//
//	@Summary	Detail role
//	@Tags		Roles
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id	path		string	true	"Role ID (UUID)"
//	@Success	200	{object}	response.SuccessBody{data=RoleResponse}
//	@Failure	400	{object}	response.ErrorBody
//	@Failure	401	{object}	response.ErrorBody
//	@Failure	403	{object}	response.ErrorBody
//	@Failure	404	{object}	response.ErrorBody
//	@Router		/roles/{id} [get]
func (h *Handler) Get(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.GetByID(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Create godoc
//
//	@Summary		Tambah role kustom
//	@Description	Role kustom selalu milik satu sekolah. Kode tidak boleh sama dengan kode role sistem. Izin: roles.create.
//	@Tags			Roles
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		RoleRequest	true	"Data role"
//	@Success		201		{object}	response.SuccessBody{data=RoleResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/roles [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req RoleRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Role berhasil dibuat", res)
}

// Update godoc
//
//	@Summary		Ubah role
//	@Description	Role sistem hanya dapat diubah pengguna platform dan kodenya tidak dapat diubah. Izin: roles.update.
//	@Tags			Roles
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string		true	"Role ID (UUID)"
//	@Param			body	body		RoleRequest	true	"Data role"
//	@Success		200		{object}	response.SuccessBody{data=RoleResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/roles/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	var req RoleRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Role berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus role
//	@Description	Role sistem dan role yang masih dipakai pengguna tidak dapat dihapus. Izin: roles.delete.
//	@Tags			Roles
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Role ID (UUID)"
//	@Success		200	{object}	response.SuccessBody
//	@Failure		400	{object}	response.ErrorBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Failure		409	{object}	response.ErrorBody
//	@Router			/roles/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, id); err != nil {
		return err
	}
	return response.OK(c, "Role berhasil dihapus", nil)
}

// Matrix godoc
//
//	@Summary		Matriks hak akses role
//	@Description	Semua halaman aktif beserta hak role tersebut, termasuk yang belum diberi akses. Izin: roles.view.
//	@Tags			Roles
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Role ID (UUID)"
//	@Success		200	{object}	response.SuccessBody{data=[]MatrixItem}
//	@Failure		400	{object}	response.ErrorBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/roles/{id}/menus [get]
func (h *Handler) Matrix(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	items, err := h.service.Matrix(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", items)
}

// UpdateMatrix godoc
//
//	@Summary		Simpan matriks hak akses role
//	@Description	Replace all dalam satu transaksi: menu yang tidak dikirim atau semua flag-nya false berarti tidak punya akses. Pemberi hanya dapat memberi hak yang ia miliki. Izin: roles.update.
//	@Tags			Roles
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string				true	"Role ID (UUID)"
//	@Param			body	body		UpdateMatrixRequest	true	"Matriks hak akses"
//	@Success		200		{object}	response.SuccessBody{data=[]MatrixItem}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Router			/roles/{id}/menus [put]
func (h *Handler) UpdateMatrix(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	var req UpdateMatrixRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	items, err := h.service.UpdateMatrix(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Hak akses berhasil disimpan", items)
}

func actorAndID(c *fiber.Ctx) (identity.Identity, uuid.UUID, error) {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return actor, uuid.Nil, err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return actor, uuid.Nil, apperror.BadRequest("ID tidak valid")
	}
	return actor, id, nil
}
