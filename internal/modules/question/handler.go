package question

import (
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul question (soal, versi, stimulus, jenis soal).
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// Types godoc
//
//	@Summary		Jenis soal aktif
//	@Description	Jenis soal yang aktif dan sudah punya grader, untuk pemilih jenis di form. Izin: question_bank.view.
//	@Tags			Bank Soal
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.SuccessBody{data=[]QuestionTypeResponse}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Router			/question-types [get]
func (h *Handler) Types(c *fiber.Ctx) error {
	items, err := h.service.Types(c.UserContext())
	if err != nil {
		return err
	}
	return response.OK(c, "OK", items)
}

// List godoc
//
//	@Summary		Daftar bank soal
//	@Description	Guru melihat soal miliknya dan soal yang dibagikan di sekolah (visibility=school); admin sekolah melihat semua. Izin: question_bank.view.
//	@Tags			Bank Soal
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			subject_id	query		string	false	"Filter mata pelajaran"
//	@Param			type_code	query		string	false	"Filter jenis soal"
//	@Param			status		query		string	false	"Filter status"	Enums(draft, active, archived)
//	@Param			tags		query		string	false	"Filter tag (pisahkan dengan koma; semua harus cocok)"
//	@Param			search		query		string	false	"Cari teks soal"
//	@Param			mine		query		bool	false	"Hanya soal milik saya"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]QuestionListItem,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/questions [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	q := ListQuery{SchoolID: school, TypeCode: c.Query("type_code"), Status: c.Query("status"), Search: c.Query("search")}
	if q.SubjectID, err = validator.QueryUUID(c, "subject_id"); err != nil {
		return err
	}
	if q.Status != "" && q.Status != StatusDraft && q.Status != StatusActive && q.Status != StatusArchived {
		return apperror.Validation([]apperror.FieldError{{Field: "status", Message: "harus draft, active, atau archived"}})
	}
	for _, t := range strings.Split(c.Query("tags"), ",") {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			q.Tags = append(q.Tags, t)
		}
	}
	if raw := c.Query("mine"); raw != "" {
		if q.Mine, err = strconv.ParseBool(raw); err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "mine", Message: "harus true atau false"}})
		}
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
//	@Summary		Detail soal
//	@Description	Metadata soal beserta versi aktif (termasuk kunci jawaban, untuk editor). Izin: question_bank.view.
//	@Tags			Bank Soal
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Question ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=QuestionResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/questions/{id} [get]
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
//	@Summary		Tambah soal
//	@Description	Membuat soal (status draft) beserta versi 1. Konten disanitasi dan divalidasi sesuai jenis soal; media direferensikan lewat media_id/data-media-id. Hanya pengguna sekolah. Izin: question_bank.create.
//	@Tags			Bank Soal
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		CreateQuestionRequest	true	"Data soal"
//	@Success		201		{object}	response.SuccessBody{data=QuestionResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/questions [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req CreateQuestionRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Soal berhasil dibuat", res)
}

// Update godoc
//
//	@Summary		Ubah soal
//	@Description	Versi aktif yang belum terkunci diubah di tempat; bila sudah terkunci (dipakai ujian) dibuat versi baru. Jenis soal tidak dapat diubah. Hanya pemilik atau admin sekolah. Izin: question_bank.update.
//	@Tags			Bank Soal
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string					true	"Question ID (UUID)"
//	@Param			school_id	query		string					false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		UpdateQuestionRequest	true	"Data soal"
//	@Success		200			{object}	response.SuccessBody{data=QuestionResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/questions/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req UpdateQuestionRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Soal berhasil diperbarui", res)
}

// SetStatus godoc
//
//	@Summary		Ubah status soal
//	@Description	draft, active, atau archived. Hanya soal active yang boleh dimasukkan ke paket ujian. Izin: question_bank.update.
//	@Tags			Bank Soal
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string			true	"Question ID (UUID)"
//	@Param			school_id	query		string			false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		StatusRequest	true	"Status baru"
//	@Success		200			{object}	response.SuccessBody{data=QuestionResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/questions/{id}/status [patch]
func (h *Handler) SetStatus(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req StatusRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.SetStatus(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Status soal berhasil diubah", res)
}

// Delete godoc
//
//	@Summary		Hapus soal
//	@Description	Soft delete; versi yang sudah dipakai ujian tetap tersimpan. Hanya pemilik atau admin sekolah. Izin: question_bank.delete.
//	@Tags			Bank Soal
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Question ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/questions/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Soal berhasil dihapus", nil)
}

// Copy godoc
//
//	@Summary		Salin soal
//	@Description	Menyalin soal yang boleh dilihat ke bank milik penyalin (versi 1, private, draft, copied_from_id terisi). Izin: question_bank.create.
//	@Tags			Bank Soal
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Question ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		201			{object}	response.SuccessBody{data=QuestionResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/questions/{id}/copy [post]
func (h *Handler) Copy(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Copy(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.Created(c, "Soal berhasil disalin", res)
}

// Versions godoc
//
//	@Summary		Riwayat versi soal
//	@Tags			Bank Soal
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Question ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=[]VersionSummary}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/questions/{id}/versions [get]
func (h *Handler) Versions(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	items, err := h.service.Versions(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", items)
}

// Version godoc
//
//	@Summary	Detail satu versi soal
//	@Tags		Bank Soal
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id			path		string	true	"Question ID (UUID)"
//	@Param		no			path		int		true	"Nomor versi"
//	@Param		school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success	200			{object}	response.SuccessBody{data=VersionResponse}
//	@Failure	400			{object}	response.ErrorBody
//	@Failure	401			{object}	response.ErrorBody
//	@Failure	403			{object}	response.ErrorBody
//	@Failure	404			{object}	response.ErrorBody
//	@Router		/questions/{id}/versions/{no} [get]
func (h *Handler) Version(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	no, err := strconv.Atoi(c.Params("no"))
	if err != nil || no < 1 {
		return apperror.BadRequest("Nomor versi tidak valid")
	}
	res, err := h.service.Version(c.UserContext(), actor, school, id, no)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Preview godoc
//
//	@Summary		Pratinjau tampilan siswa
//	@Description	Versi aktif seperti yang dilihat siswa: diacak dengan seed, tanpa kunci jawaban, penilaian, maupun pembahasan. Izin: question_bank.view.
//	@Tags			Bank Soal
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Question ID (UUID)"
//	@Param			seed		query		int		false	"Seed pengacakan"	default(1)
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=StudentQuestion}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/questions/{id}/preview [get]
func (h *Handler) Preview(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	seed, err := strconv.ParseInt(c.Query("seed", "1"), 10, 32)
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "seed", Message: "harus berupa angka"}})
	}
	res, err := h.service.Preview(c.UserContext(), actor, school, id, int32(seed))
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Validate godoc
//
//	@Summary		Validasi dan pratinjau soal
//	@Description	Menjalankan sanitasi dan validasi sesuai jenis soal lalu mengembalikan pratinjau siswa, tanpa menyimpan. Izin: question_bank.create.
//	@Tags			Bank Soal
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		ValidateQuestionRequest	true	"Data soal"
//	@Success		200		{object}	response.SuccessBody{data=ValidateResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/questions/validate [post]
func (h *Handler) Validate(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req ValidateQuestionRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Validate(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Soal valid", res)
}

// ListStimuli godoc
//
//	@Summary		Daftar teks bacaan
//	@Description	Teks bacaan (stimulus) di sekolah. Izin: question_bank.view.
//	@Tags			Bank Soal
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			search		query		string	false	"Cari judul"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]StimulusResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/stimuli [get]
func (h *Handler) ListStimuli(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	p := pagination.FromQuery(c)
	items, meta, err := h.service.ListStimuli(c.UserContext(), actor, school, c.Query("search"), p.Page, p.Limit)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

// GetStimulus godoc
//
//	@Summary	Detail teks bacaan
//	@Tags		Bank Soal
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id			path		string	true	"Stimulus ID (UUID)"
//	@Param		school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success	200			{object}	response.SuccessBody{data=StimulusResponse}
//	@Failure	400			{object}	response.ErrorBody
//	@Failure	401			{object}	response.ErrorBody
//	@Failure	403			{object}	response.ErrorBody
//	@Failure	404			{object}	response.ErrorBody
//	@Router		/stimuli/{id} [get]
func (h *Handler) GetStimulus(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.GetStimulus(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// CreateStimulus godoc
//
//	@Summary		Tambah teks bacaan
//	@Description	Body HTML disanitasi. Hanya pengguna sekolah. Izin: question_bank.create.
//	@Tags			Bank Soal
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		StimulusRequest	true	"Teks bacaan"
//	@Success		201		{object}	response.SuccessBody{data=StimulusResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/stimuli [post]
func (h *Handler) CreateStimulus(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req StimulusRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.CreateStimulus(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Teks bacaan berhasil dibuat", res)
}

// UpdateStimulus godoc
//
//	@Summary		Ubah teks bacaan
//	@Description	Ditolak (409) bila dipakai versi soal yang sudah terkunci ujian. Hanya pembuat atau admin sekolah. Izin: question_bank.update.
//	@Tags			Bank Soal
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string			true	"Stimulus ID (UUID)"
//	@Param			school_id	query		string			false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		StimulusRequest	true	"Teks bacaan"
//	@Success		200			{object}	response.SuccessBody{data=StimulusResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/stimuli/{id} [put]
func (h *Handler) UpdateStimulus(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req StimulusRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdateStimulus(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Teks bacaan berhasil diperbarui", res)
}

// DeleteStimulus godoc
//
//	@Summary		Hapus teks bacaan
//	@Description	Soft delete; ditolak (409) bila masih dipakai versi aktif soal. Izin: question_bank.delete.
//	@Tags			Bank Soal
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Stimulus ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/stimuli/{id} [delete]
func (h *Handler) DeleteStimulus(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.DeleteStimulus(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Teks bacaan berhasil dihapus", nil)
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
