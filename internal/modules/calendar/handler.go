package calendar

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul calendar (hari libur).
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// List godoc
//
//	@Summary		Daftar hari libur
//	@Description	Hari libur sekolah, urut tanggal. Filter from/to memilih libur yang beririsan dengan rentang. Izin: school_holidays.view.
//	@Tags			Hari Libur
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			from		query		string	false	"Tanggal awal (YYYY-MM-DD)"
//	@Param			to			query		string	false	"Tanggal akhir (YYYY-MM-DD)"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]HolidayResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/holidays [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	p := pagination.FromQuery(c)
	items, meta, err := h.service.List(c.UserContext(), actor, ListQuery{SchoolID: school, From: c.Query("from"),
		To: c.Query("to"), Page: p.Page, Limit: p.Limit})
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

// Create godoc
//
//	@Summary		Tambah hari libur
//	@Description	Libur satu hari: start_date = end_date. Libur panjang cukup satu baris (maks 367 hari). Tidak mengubah presensi yang sudah tercatat. Izin: school_holidays.create.
//	@Tags			Hari Libur
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		HolidayRequest	true	"Data hari libur"
//	@Success		201		{object}	response.SuccessBody{data=HolidayResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/holidays [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req HolidayRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Hari libur berhasil ditambahkan", res)
}

// Update godoc
//
//	@Summary		Ubah hari libur
//	@Description	Izin: school_holidays.update.
//	@Tags			Hari Libur
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string			true	"Holiday ID (UUID)"
//	@Param			school_id	query		string			false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		HolidayRequest	true	"Data hari libur"
//	@Success		200			{object}	response.SuccessBody{data=HolidayResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/holidays/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req HolidayRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Hari libur berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus hari libur
//	@Description	Izin: school_holidays.delete.
//	@Tags			Hari Libur
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Holiday ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/holidays/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Hari libur berhasil dihapus", nil)
}

func actorAndSchool(c *fiber.Ctx) (identity.Identity, *uuid.UUID, error) {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return actor, nil, err
	}
	school, err := validator.QueryUUID(c, "school_id")
	return actor, school, err
}

func actorSchoolAndID(c *fiber.Ctx) (identity.Identity, *uuid.UUID, uuid.UUID, error) {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return actor, nil, uuid.Nil, err
	}
	id, err := validator.ParamUUID(c, "id")
	return actor, school, id, err
}
