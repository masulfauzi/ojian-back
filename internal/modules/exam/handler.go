package exam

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

// Handler adalah lapisan HTTP modul exam (paket ujian).
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// List godoc
//
//	@Summary		Daftar paket ujian
//	@Description	Paket ujian sekolah, terbaru dulu. Izin: exams.view.
//	@Tags			Paket Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			subject_id	query		string	false	"Filter mata pelajaran"
//	@Param			status		query		string	false	"draft | published | archived"
//	@Param			search		query		string	false	"Cari judul"
//	@Param			mine		query		bool	false	"Hanya paket buatan saya"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]ExamResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/exams [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	subject, err := validator.QueryUUID(c, "subject_id")
	if err != nil {
		return err
	}
	q := ListQuery{SchoolID: school, SubjectID: subject, Status: c.Query("status"), Search: c.Query("search")}
	switch q.Status {
	case "", StatusDraft, StatusPublished, StatusArchived:
	default:
		return apperror.Validation([]apperror.FieldError{{Field: "status", Message: "harus draft, published, atau archived"}})
	}
	if raw := c.Query("mine"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "mine", Message: "harus true atau false"}})
		}
		q.Mine = v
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
//	@Summary		Detail paket ujian
//	@Description	Beserta daftar soal (versi, bobot, bagian). Izin: exams.view.
//	@Tags			Paket Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Exam ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=ExamResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/exams/{id} [get]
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
//	@Summary		Buat paket ujian
//	@Description	Paket baru berstatus draft milik pembuat. Izin: exams.create.
//	@Tags			Paket Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		ExamRequest	true	"Data paket"
//	@Success		201		{object}	response.SuccessBody{data=ExamResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		422		{object}	response.ErrorBody
//	@Router			/exams [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req ExamRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Paket ujian berhasil dibuat", res)
}

// Update godoc
//
//	@Summary		Ubah paket ujian
//	@Description	Hanya paket draft milik sendiri (admin sekolah: semua). Paket yang sudah dipublikasikan → 409. Izin: exams.update.
//	@Tags			Paket Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string		true	"Exam ID (UUID)"
//	@Param			school_id	query		string		false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		ExamRequest	true	"Data paket"
//	@Success		200			{object}	response.SuccessBody{data=ExamResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exams/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req ExamRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Paket ujian berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus paket ujian
//	@Description	Hanya paket draft (soft delete). Paket yang sudah dipublikasikan diarsipkan saja. Izin: exams.delete.
//	@Tags			Paket Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Exam ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exams/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Paket ujian berhasil dihapus", nil)
}

// SetQuestions godoc
//
//	@Summary		Atur soal paket
//	@Description	Mengganti seluruh soal paket draft; urutan array = urutan soal. Soal harus active dan jenisnya didukung; versi = versi aktif saat ini. Izin: exams.update.
//	@Tags			Paket Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string				true	"Exam ID (UUID)"
//	@Param			school_id	query		string				false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		SetQuestionsRequest	true	"Daftar soal"
//	@Success		200			{object}	response.SuccessBody{data=ExamResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exams/{id}/questions [put]
func (h *Handler) SetQuestions(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req SetQuestionsRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.SetQuestions(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Soal paket berhasil diperbarui", res)
}

// Publish godoc
//
//	@Summary		Publikasikan paket ujian
//	@Description	Mengunci versi soal dan menghitung jumlah soal serta total bobot. Paket tanpa soal → 409. Izin: exams.update.
//	@Tags			Paket Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Exam ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=ExamResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exams/{id}/publish [post]
func (h *Handler) Publish(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Publish(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Paket ujian berhasil dipublikasikan", res)
}

// Archive godoc
//
//	@Summary		Arsipkan paket ujian
//	@Description	Paket published → archived (tidak dapat dipilih untuk jadwal baru). Izin: exams.update.
//	@Tags			Paket Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Exam ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=ExamResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/exams/{id}/archive [patch]
func (h *Handler) Archive(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Archive(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Paket ujian berhasil diarsipkan", res)
}

// Duplicate godoc
//
//	@Summary		Duplikat paket ujian
//	@Description	Membuat draft baru milik aktor dengan versi aktif terbaru tiap soal (soal yang sudah dihapus dilewati). Izin: exams.create.
//	@Tags			Paket Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Exam ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		201			{object}	response.SuccessBody{data=ExamResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/exams/{id}/duplicate [post]
func (h *Handler) Duplicate(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Duplicate(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.Created(c, "Paket ujian berhasil diduplikat", res)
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
