package subject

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

// Handler adalah lapisan HTTP modul subject.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// List godoc
//
//	@Summary		Daftar mata pelajaran
//	@Description	Mata pelajaran sekolah, urut nama. Izin: subjects.view.
//	@Tags			Mata Pelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			search		query		string	false	"Cari kode atau nama"
//	@Param			is_active	query		bool	false	"Filter status aktif"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]SubjectResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/subjects [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	q := ListQuery{SchoolID: school, Search: c.Query("search")}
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
//	@Summary	Detail mata pelajaran
//	@Tags		Mata Pelajaran
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id			path		string	true	"Subject ID (UUID)"
//	@Param		school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success	200			{object}	response.SuccessBody{data=SubjectResponse}
//	@Failure	400			{object}	response.ErrorBody
//	@Failure	401			{object}	response.ErrorBody
//	@Failure	403			{object}	response.ErrorBody
//	@Failure	404			{object}	response.ErrorBody
//	@Router		/subjects/{id} [get]
func (h *Handler) Get(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Get(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Create godoc
//
//	@Summary		Tambah mata pelajaran
//	@Description	Kode dan nama unik per sekolah (tanpa membedakan huruf besar/kecil). Izin: subjects.create.
//	@Tags			Mata Pelajaran
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		CreateSubjectRequest	true	"Data mata pelajaran"
//	@Success		201		{object}	response.SuccessBody{data=SubjectResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/subjects [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req CreateSubjectRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Mata pelajaran berhasil dibuat", res)
}

// Update godoc
//
//	@Summary		Ubah mata pelajaran
//	@Description	Mengubah kode, nama, dan status aktif. Izin: subjects.update.
//	@Tags			Mata Pelajaran
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string					true	"Subject ID (UUID)"
//	@Param			school_id	query		string					false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		UpdateSubjectRequest	true	"Data mata pelajaran"
//	@Success		200			{object}	response.SuccessBody{data=SubjectResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/subjects/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req UpdateSubjectRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Mata pelajaran berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus mata pelajaran
//	@Description	Mata pelajaran yang sudah dipakai soal tidak dapat dihapus (409); nonaktifkan saja. Izin: subjects.delete.
//	@Tags			Mata Pelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Subject ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/subjects/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Mata pelajaran berhasil dihapus", nil)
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
