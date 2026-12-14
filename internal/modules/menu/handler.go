package menu

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul menu.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// List godoc
//
//	@Summary		Pohon menu
//	@Description	Seluruh menu (termasuk nonaktif) dalam bentuk pohon, untuk halaman manajemen menu. Izin: menus.view.
//	@Tags			Menus
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.SuccessBody{data=[]MenuResponse}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Router			/menus [get]
func (h *Handler) List(c *fiber.Ctx) error {
	tree, err := h.service.Tree(c.UserContext())
	if err != nil {
		return err
	}
	return response.OK(c, "OK", tree)
}

// Get godoc
//
//	@Summary	Detail menu
//	@Tags		Menus
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id	path		string	true	"Menu ID (UUID)"
//	@Success	200	{object}	response.SuccessBody{data=MenuResponse}
//	@Failure	400	{object}	response.ErrorBody
//	@Failure	401	{object}	response.ErrorBody
//	@Failure	403	{object}	response.ErrorBody
//	@Failure	404	{object}	response.ErrorBody
//	@Router		/menus/{id} [get]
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
//	@Summary		Tambah menu
//	@Description	Hanya pengguna platform. Menu page wajib punya path; induk harus bertipe group; kedalaman maksimal 2. Izin: menus.create.
//	@Tags			Menus
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		MenuRequest	true	"Data menu"
//	@Success		201		{object}	response.SuccessBody{data=MenuResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/menus [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req MenuRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Menu berhasil dibuat", res)
}

// Update godoc
//
//	@Summary		Ubah menu
//	@Description	Kode menu sistem tidak dapat diubah. Izin: menus.update.
//	@Tags			Menus
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string		true	"Menu ID (UUID)"
//	@Param			body	body		MenuRequest	true	"Data menu"
//	@Success		200		{object}	response.SuccessBody{data=MenuResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/menus/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := parseID(c)
	if err != nil {
		return err
	}
	var req MenuRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Menu berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus menu
//	@Description	Menu sistem dan menu yang masih punya anak tidak dapat dihapus. Izin: menus.delete.
//	@Tags			Menus
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Menu ID (UUID)"
//	@Success		200	{object}	response.SuccessBody
//	@Failure		400	{object}	response.ErrorBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Failure		409	{object}	response.ErrorBody
//	@Router			/menus/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := parseID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, id); err != nil {
		return err
	}
	return response.OK(c, "Menu berhasil dihapus", nil)
}

// Reorder godoc
//
//	@Summary		Ubah urutan dan induk menu
//	@Description	Mengubah parent_id dan sort_order beberapa menu sekaligus dalam satu transaksi. Izin: menus.update.
//	@Tags			Menus
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		ReorderRequest	true	"Daftar perubahan"
//	@Success		200		{object}	response.SuccessBody
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Router			/menus/reorder [patch]
func (h *Handler) Reorder(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req ReorderRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	if err := h.service.Reorder(c.UserContext(), actor, req); err != nil {
		return err
	}
	return response.OK(c, "Urutan menu berhasil diperbarui", nil)
}

func parseID(c *fiber.Ctx) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return uuid.Nil, apperror.BadRequest("ID tidak valid")
	}
	return id, nil
}
