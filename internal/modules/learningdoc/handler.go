package learningdoc

import (
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul learningdoc.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

func semester(c *fiber.Ctx) (string, string) {
	return c.Query("semester_id"), c.Get(semesterctx.Header)
}

func actorSchool(c *fiber.Ctx) (identity.Identity, *uuid.UUID, error) {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return actor, nil, err
	}
	school, err := validator.QueryUUID(c, "school_id")
	return actor, school, err
}

func actorSchoolID(c *fiber.Ctx) (identity.Identity, *uuid.UUID, uuid.UUID, error) {
	actor, school, err := actorSchool(c)
	if err != nil {
		return actor, nil, uuid.Nil, err
	}
	id, err := validator.ParamUUID(c, "id")
	return actor, school, id, err
}

// ---- jenis perangkat ----

// ListTypes godoc
//
//	@Summary		Jenis perangkat pembelajaran
//	@Description	Semua jenis perangkat sekolah (aktif dan nonaktif), urut sort_order. Izin: learning_doc_types.view.
//	@Tags			Perangkat Pembelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=[]DocTypeResponse}
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/learning-doc-types [get]
func (h *Handler) ListTypes(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	res, err := h.service.ListTypes(c.UserContext(), actor, school)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// CreateType godoc
//
//	@Summary		Tambah jenis perangkat
//	@Description	Kode unik per sekolah (huruf besar, angka, _ dan -). scope subject = satu dokumen per guru × mapel × tingkat; class = per guru × mapel × kelas. Duplikat kode 409. Izin: learning_doc_types.create.
//	@Tags			Perangkat Pembelajaran
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		DocTypeRequest	true	"Jenis perangkat"
//	@Success		201		{object}	response.SuccessBody{data=DocTypeResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/learning-doc-types [post]
func (h *Handler) CreateType(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req DocTypeRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.CreateType(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Jenis perangkat ditambahkan", res)
}

// UpdateType godoc
//
//	@Summary		Ubah jenis perangkat
//	@Description	Mengganti semua field. scope tidak dapat diubah bila sudah ada pengumpulan (409 IN_USE). Izin: learning_doc_types.update.
//	@Tags			Perangkat Pembelajaran
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string			true	"ID jenis perangkat"
//	@Param			body	body		DocTypeRequest	true	"Jenis perangkat"
//	@Success		200		{object}	response.SuccessBody{data=DocTypeResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/learning-doc-types/{id} [put]
func (h *Handler) UpdateType(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req DocTypeRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdateType(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Jenis perangkat diperbarui", res)
}

// DeleteType godoc
//
//	@Summary		Hapus jenis perangkat
//	@Description	Jenis yang sudah memiliki pengumpulan tidak dapat dihapus (409 IN_USE); nonaktifkan saja. Izin: learning_doc_types.delete.
//	@Tags			Perangkat Pembelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"ID jenis perangkat"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/learning-doc-types/{id} [delete]
func (h *Handler) DeleteType(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolID(c)
	if err != nil {
		return err
	}
	if err := h.service.DeleteType(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Jenis perangkat dihapus", nil)
}

// LoadPreset godoc
//
//	@Summary		Muat preset jenis perangkat
//	@Description	merdeka: Modul Ajar, ATP, Prota, Promes, KKTP/Asesmen. k13: RPP, Silabus, Prota, Promes, KKM. Idempoten: kode yang sudah ada dilewati (skipped). Izin: learning_doc_types.create.
//	@Tags			Perangkat Pembelajaran
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		PresetRequest	true	"Preset"
//	@Success		200		{object}	response.SuccessBody{data=PresetResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Router			/learning-doc-types/presets [post]
func (h *Handler) LoadPreset(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req PresetRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.LoadPreset(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Preset dimuat", res)
}

// ---- pengaturan semester ----

// ListRequirements godoc
//
//	@Summary		Pengaturan perangkat per semester
//	@Description	Setiap jenis perangkat dengan batas waktu dan status diminta pada semester kerja. Tanpa pengaturan khusus (configured=false) jenis aktif diminta tanpa batas waktu. Izin: learning_doc_types.view.
//	@Tags			Perangkat Pembelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=RequirementListResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Router			/learning-doc-requirements [get]
func (h *Handler) ListRequirements(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.ListRequirements(c.UserContext(), actor, school, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// PutRequirements godoc
//
//	@Summary		Simpan pengaturan perangkat per semester
//	@Description	Upsert batas waktu (due_date, null = tanpa batas) dan is_active (false = tidak diminta semester ini) per jenis untuk semester kerja. Izin: learning_doc_types.update.
//	@Tags			Perangkat Pembelajaran
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string				false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string				false	"Alternatif semester_id"
//	@Param			body			body		RequirementsRequest	true	"Pengaturan"
//	@Success		200				{object}	response.SuccessBody{data=RequirementListResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Router			/learning-doc-requirements [put]
func (h *Handler) PutRequirements(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req RequirementsRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.PutRequirements(c.UserContext(), actor, req, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "Pengaturan disimpan", res)
}

// ---- guru ----

// MyObligations godoc
//
//	@Summary		Perangkat saya
//	@Description	Kewajiban perangkat guru yang login pada semester kerja, diturunkan dari tugas mengajarnya (jenis scope subject: per mapel × tingkat; class: per mapel × kelas), beserta status (pending bila belum ada unggahan), batas waktu, dan lewat batas. Izin: my_learning_docs.view.
//	@Tags			Perangkat Pembelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=MyObligationsResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/learning-docs/me [get]
func (h *Handler) MyObligations(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.MyObligations(c.UserContext(), actor, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

func formUUID(c *fiber.Ctx, key string, required bool) (*uuid.UUID, error) {
	raw := strings.TrimSpace(c.FormValue(key))
	if raw == "" {
		if required {
			return nil, apperror.Validation([]apperror.FieldError{{Field: key, Message: "wajib diisi"}})
		}
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: key, Message: "harus UUID"}})
	}
	return &id, nil
}

// Upload godoc
//
//	@Summary		Unggah berkas perangkat
//	@Description	Menambahkan satu berkas (pdf, docx, xlsx, pptx, jpg, png, webp; ukuran maksimal LEARNING_DOC_MAX_FILE_MB) ke kewajiban sendiri. Isi grade_level untuk jenis scope subject atau class_id untuk scope class. Hanya saat pending atau revisi (409 LEARNING_DOC_LOCKED); bukan kewajiban 422 LEARNING_DOC_NOT_REQUIRED; jenis berkas 415; terlalu besar 413. Izin: my_learning_docs.create.
//	@Tags			Perangkat Pembelajaran
//	@Accept			multipart/form-data
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			doc_type_id		formData	string	true	"Jenis perangkat"
//	@Param			subject_id		formData	string	true	"Mapel"
//	@Param			grade_level		formData	int		false	"Tingkat (scope subject)"
//	@Param			class_id		formData	string	false	"Kelas (scope class)"
//	@Param			file			formData	file	true	"Berkas"
//	@Success		201				{object}	response.SuccessBody{data=SubmissionDetail}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		413				{object}	response.ErrorBody
//	@Failure		415				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/learning-docs/me/files [post]
func (h *Handler) Upload(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	docType, err := formUUID(c, "doc_type_id", true)
	if err != nil {
		return err
	}
	subject, err := formUUID(c, "subject_id", true)
	if err != nil {
		return err
	}
	class, err := formUUID(c, "class_id", false)
	if err != nil {
		return err
	}
	req := UploadRequest{DocTypeID: *docType, SubjectID: *subject, ClassID: class}
	if raw := strings.TrimSpace(c.FormValue("grade_level")); raw != "" {
		g, err := strconv.Atoi(raw)
		if err != nil || g < 1 || g > 13 {
			return apperror.Validation([]apperror.FieldError{{Field: "grade_level", Message: "harus 1 sampai 13"}})
		}
		req.GradeLevel = int16(g)
	}
	if (req.GradeLevel == 0) == (class == nil) {
		return apperror.Validation([]apperror.FieldError{{Field: "grade_level", Message: "isi salah satu: grade_level atau class_id"}})
	}
	fh, err := c.FormFile("file")
	if err != nil {
		return apperror.BadRequest("Berkas wajib diunggah pada field 'file'")
	}
	if fh.Size > h.service.opts.MaxFileBytes {
		return TooLarge(h.service.opts.MaxFileBytes)
	}
	f, err := fh.Open()
	if err != nil {
		return apperror.BadRequest("Berkas tidak dapat dibaca")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, h.service.opts.MaxFileBytes+1))
	if err != nil {
		return apperror.BadRequest("Berkas tidak dapat dibaca")
	}
	req.Filename, req.Data = fh.Filename, data
	q, hd := semester(c)
	res, err := h.service.Upload(c.UserContext(), actor, req, q, hd)
	if err != nil {
		return err
	}
	return response.Created(c, "Berkas diunggah", res)
}

// MySubmission godoc
//
//	@Summary		Detail perangkat saya
//	@Description	Pengumpulan milik sendiri beserta berkas (URL unduhan bertanda tangan) dan riwayat. Milik guru lain 404. Izin: my_learning_docs.view.
//	@Tags			Perangkat Pembelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"ID pengumpulan"
//	@Success		200	{object}	response.SuccessBody{data=SubmissionDetail}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/learning-docs/me/submissions/{id} [get]
func (h *Handler) MySubmission(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.service.MySubmission(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// RemoveFile godoc
//
//	@Summary		Hapus berkas perangkat
//	@Description	Menghapus satu berkas dari pengumpulan sendiri (pending atau revisi). Izin: my_learning_docs.delete.
//	@Tags			Perangkat Pembelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"ID pengumpulan"
//	@Param			media_id	path		string	true	"ID berkas"
//	@Success		200			{object}	response.SuccessBody{data=SubmissionDetail}
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/learning-docs/me/submissions/{id}/files/{media_id} [delete]
func (h *Handler) RemoveFile(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	mediaID, err := validator.ParamUUID(c, "media_id")
	if err != nil {
		return err
	}
	res, err := h.service.RemoveFile(c.UserContext(), actor, id, mediaID)
	if err != nil {
		return err
	}
	return response.OK(c, "Berkas dihapus", res)
}

// Submit godoc
//
//	@Summary		Ajukan perangkat
//	@Description	Mengajukan pengumpulan sendiri untuk diverifikasi (pending/revisi → submitted, versi +1). Minimal satu berkas (422 LEARNING_DOC_EMPTY). Izin: my_learning_docs.update.
//	@Tags			Perangkat Pembelajaran
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string		true	"ID pengumpulan"
//	@Param			body	body		NoteRequest	false	"Catatan untuk peninjau"
//	@Success		200		{object}	response.SuccessBody{data=SubmissionDetail}
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Failure		422		{object}	response.ErrorBody
//	@Router			/learning-docs/me/submissions/{id}/submit [post]
func (h *Handler) Submit(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req NoteRequest
	if len(c.Body()) > 0 {
		if err := h.validate.BindBody(c, &req); err != nil {
			return err
		}
	}
	res, err := h.service.Submit(c.UserContext(), actor, id, req.Note)
	if err != nil {
		return err
	}
	return response.OK(c, "Perangkat diajukan", res)
}

// ---- peninjau ----

// Queue godoc
//
//	@Summary		Antrean verifikasi perangkat
//	@Description	Pengumpulan semester kerja. Tanpa status: submitted, revision, approved; status dapat berisi beberapa nilai dipisah koma (pending = sudah unggah, belum diajukan). Izin: learning_doc_review.view.
//	@Tags			Perangkat Pembelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			status			query		string	false	"pending, submitted, revision, approved (koma)"
//	@Param			teacher_id		query		string	false	"Guru"
//	@Param			subject_id		query		string	false	"Mapel"
//	@Param			doc_type_id		query		string	false	"Jenis perangkat"
//	@Success		200				{object}	response.SuccessBody{data=QueueResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/learning-docs/submissions [get]
func (h *Handler) Queue(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	var f SubmissionFilter
	if f.TeacherID, err = validator.QueryUUID(c, "teacher_id"); err != nil {
		return err
	}
	if f.SubjectID, err = validator.QueryUUID(c, "subject_id"); err != nil {
		return err
	}
	if f.DocTypeID, err = validator.QueryUUID(c, "doc_type_id"); err != nil {
		return err
	}
	for _, st := range strings.Split(c.Query("status"), ",") {
		st = strings.TrimSpace(st)
		if st == "" {
			continue
		}
		if _, ok := statusLabel[st]; !ok {
			return apperror.Validation([]apperror.FieldError{{Field: "status", Message: "harus pending, submitted, revision, atau approved"}})
		}
		f.Statuses = append(f.Statuses, st)
	}
	q, hd := semester(c)
	res, err := h.service.Queue(c.UserContext(), actor, school, f, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// ReviewDetail godoc
//
//	@Summary		Detail pengumpulan (peninjau)
//	@Description	Pengumpulan beserta berkas (URL unduhan bertanda tangan) dan riwayat. Izin: learning_doc_review.view.
//	@Tags			Perangkat Pembelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"ID pengumpulan"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=SubmissionDetail}
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/learning-docs/submissions/{id} [get]
func (h *Handler) ReviewDetail(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolID(c)
	if err != nil {
		return err
	}
	res, err := h.service.ReviewDetail(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

func (h *Handler) review(c *fiber.Ctx, action, msg string) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req NoteRequest
	if len(c.Body()) > 0 {
		if err := h.validate.BindBody(c, &req); err != nil {
			return err
		}
	}
	res, err := h.service.Review(c.UserContext(), actor, id, action, req.Note)
	if err != nil {
		return err
	}
	return response.OK(c, msg, res)
}

// Approve godoc
//
//	@Summary		Terima perangkat
//	@Description	submitted → approved (catatan opsional). Status lain 409 LEARNING_DOC_STATUS_INVALID. Perangkat milik sendiri 403 LEARNING_DOC_SELF_REVIEW (berlaku untuk semua role; pemilik = teacher.id). Izin: learning_doc_review.update.
//	@Tags			Perangkat Pembelajaran
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string		true	"ID pengumpulan"
//	@Param			body	body		NoteRequest	false	"Catatan"
//	@Success		200		{object}	response.SuccessBody{data=SubmissionDetail}
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE dan LEARNING_DOC_SELF_REVIEW"
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/learning-docs/submissions/{id}/approve [post]
func (h *Handler) Approve(c *fiber.Ctx) error {
	return h.review(c, ActionApprove, "Perangkat diterima")
}

// RequestRevision godoc
//
//	@Summary		Minta revisi perangkat
//	@Description	submitted → revision; catatan wajib. Guru dapat mengganti berkas lalu mengajukan ulang. Perangkat milik sendiri 403 LEARNING_DOC_SELF_REVIEW (berlaku untuk semua role; pemilik = teacher.id). Izin: learning_doc_review.update.
//	@Tags			Perangkat Pembelajaran
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string		true	"ID pengumpulan"
//	@Param			body	body		NoteRequest	true	"Catatan revisi"
//	@Success		200		{object}	response.SuccessBody{data=SubmissionDetail}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE dan LEARNING_DOC_SELF_REVIEW"
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/learning-docs/submissions/{id}/revision [post]
func (h *Handler) RequestRevision(c *fiber.Ctx) error {
	return h.review(c, ActionRevision, "Revisi diminta")
}

// Reopen godoc
//
//	@Summary		Buka ulang perangkat yang diterima
//	@Description	approved → revision; catatan wajib. Setelah dibuka ulang guru dapat mengganti berkas. Perangkat milik sendiri 403 LEARNING_DOC_SELF_REVIEW (berlaku untuk semua role; pemilik = teacher.id). Izin: learning_doc_review.update.
//	@Tags			Perangkat Pembelajaran
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string		true	"ID pengumpulan"
//	@Param			body	body		NoteRequest	true	"Alasan"
//	@Success		200		{object}	response.SuccessBody{data=SubmissionDetail}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE dan LEARNING_DOC_SELF_REVIEW"
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/learning-docs/submissions/{id}/reopen [post]
func (h *Handler) Reopen(c *fiber.Ctx) error {
	return h.review(c, ActionReopen, "Perangkat dibuka ulang")
}

// FileURL godoc
//
//	@Summary		URL unduhan berkas perangkat
//	@Description	URL bertanda tangan berumur pendek (attachment). Pemilik pengumpulan, atau pemegang learning_doc_review.view / learning_doc_recap.view di sekolah yang sama; selain itu 404. Izin: my_learning_docs.view atau learning_doc_review.view.
//	@Tags			Perangkat Pembelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"ID pengumpulan"
//	@Param			media_id	path		string	true	"ID berkas"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=FileURLResponse}
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/learning-docs/submissions/{id}/files/{media_id}/url [get]
func (h *Handler) FileURL(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolID(c)
	if err != nil {
		return err
	}
	mediaID, err := validator.ParamUUID(c, "media_id")
	if err != nil {
		return err
	}
	res, err := h.service.FileURL(c.UserContext(), actor, school, id, mediaID)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// ---- rekap ----

// Completeness godoc
//
//	@Summary		Rekap kelengkapan perangkat
//	@Description	Kewajiban wajib semester kerja: jumlah per status, lewat batas (batas waktu lewat dan belum diajukan/diterima), completion_percent (diterima/wajib) dan progress_percent ((diajukan+diterima)/wajib) untuk sekolah, per guru, per mapel, dan per jenis. Izin: learning_doc_recap.view.
//	@Tags			Perangkat Pembelajaran
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=CompletenessResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/learning-docs/completeness [get]
func (h *Handler) Completeness(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.Completeness(c.UserContext(), actor, school, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// ExportCompleteness godoc
//
//	@Summary		Ekspor rekap kelengkapan (Excel)
//	@Description	Sheet Ringkasan, Per Guru, Per Mapel, Per Jenis, dan Rincian (setiap kewajiban dengan status, batas waktu, versi, dan catatan peninjau) untuk supervisi/akreditasi. Izin: learning_doc_recap.view.
//	@Tags			Perangkat Pembelajaran
//	@Produce		application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
//	@Security		BearerAuth
//	@Param			school_id		query	string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query	string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header	string	false	"Alternatif semester_id"
//	@Success		200				{file}	binary
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/learning-docs/completeness/export [get]
func (h *Handler) ExportCompleteness(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	f, err := h.service.ExportCompleteness(c.UserContext(), actor, school, q, hd)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, f.ContentType)
	c.Set(fiber.HeaderContentDisposition, `attachment; filename="`+f.Filename+`"; filename*=UTF-8''`+url.PathEscape(f.Filename))
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Status(fiber.StatusOK).Send(f.Data)
}
