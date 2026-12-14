package school

import (
	"strconv"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul school.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// List godoc
//
//	@Summary		Daftar sekolah
//	@Description	User platform melihat semua sekolah; user sekolah hanya sekolahnya sendiri. Izin: schools.view.
//	@Tags			Schools
//	@Produce		json
//	@Security		BearerAuth
//	@Param			page			query		int		false	"Nomor halaman"					default(1)
//	@Param			limit			query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Param			search			query		string	false	"Cari nama, kode, atau NPSN"
//	@Param			education_level	query		string	false	"Filter jenjang"	Enums(SD, SMP, SMA, SMK, MI, MTS, MA, LAINNYA)
//	@Param			is_active		query		bool	false	"Filter status aktif"
//	@Success		200				{object}	response.SuccessBody{data=[]SchoolResponse,meta=pagination.Meta}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/schools [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q := ListQuery{Search: c.Query("search"), EducationLevel: c.Query("education_level")}
	if raw := c.Query("is_active"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "is_active", Message: "harus true atau false"}})
		}
		q.IsActive = &v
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
//	@Summary	Detail sekolah
//	@Tags		Schools
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id	path		string	true	"School ID (UUID)"
//	@Success	200	{object}	response.SuccessBody{data=SchoolResponse}
//	@Failure	400	{object}	response.ErrorBody
//	@Failure	401	{object}	response.ErrorBody
//	@Failure	403	{object}	response.ErrorBody
//	@Failure	404	{object}	response.ErrorBody
//	@Router		/schools/{id} [get]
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
//	@Summary		Tambah sekolah
//	@Description	Hanya pengguna platform. Kode dinormalisasi ke huruf kecil. Izin: schools.create.
//	@Tags			Schools
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		SchoolRequest	true	"Data sekolah"
//	@Success		201		{object}	response.SuccessBody{data=SchoolResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/schools [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req SchoolRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Sekolah berhasil dibuat", res)
}

// Update godoc
//
//	@Summary		Ubah sekolah
//	@Description	Admin sekolah hanya dapat mengubah profil sekolahnya sendiri (tanpa kode dan status). Izin: schools.update.
//	@Tags			Schools
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string			true	"School ID (UUID)"
//	@Param			body	body		SchoolRequest	true	"Data sekolah"
//	@Success		200		{object}	response.SuccessBody{data=SchoolResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/schools/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	var req SchoolRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Sekolah berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus sekolah (soft delete)
//	@Description	Hanya pengguna platform; ditolak bila sekolah masih memiliki pengguna. Izin: schools.delete.
//	@Tags			Schools
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"School ID (UUID)"
//	@Success		200	{object}	response.SuccessBody
//	@Failure		400	{object}	response.ErrorBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Failure		409	{object}	response.ErrorBody
//	@Router			/schools/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, id); err != nil {
		return err
	}
	return response.OK(c, "Sekolah berhasil dihapus", nil)
}

func actorAndID(c *fiber.Ctx) (actor identity.Identity, id uuid.UUID, err error) {
	actor, err = middleware.MustCurrentUser(c)
	if err != nil {
		return actor, uuid.Nil, err
	}
	id, err = uuid.Parse(c.Params("id"))
	if err != nil {
		return actor, uuid.Nil, apperror.BadRequest("ID tidak valid")
	}
	return actor, id, nil
}
