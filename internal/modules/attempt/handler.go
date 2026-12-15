package attempt

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul attempt (pengerjaan, pengawasan, penilaian).
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// MyExams godoc
//
//	@Summary		Ujian saya
//	@Description	Jadwal ujian milik siswa yang login (7 hari terakhir dan yang akan datang). Izin: my_exams.view.
//	@Tags			Pengerjaan Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.SuccessBody{data=[]MyExamResponse}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Router			/my-exams [get]
func (h *Handler) MyExams(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	res, err := h.service.MyExams(c.UserContext(), actor)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Start godoc
//
//	@Summary		Mulai mengerjakan
//	@Description	Memulai pengerjaan (token wajib bila jadwal memakai token; 5 percobaan salah per menit, lalu 429). Bila ada pengerjaan berjalan, pengerjaan itu dikembalikan tanpa token. Pengerjaan baru hanya bila event ujian induk aktif (409 EXAM_EVENT_NOT_ACTIVE). Izin: my_exams.view.
//	@Tags			Pengerjaan Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string			true	"Schedule ID (UUID)"
//	@Param			body	body		StartRequest	false	"Token"
//	@Success		200		{object}	response.SuccessBody{data=AttemptView}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Failure		422		{object}	response.ErrorBody
//	@Failure		429		{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/start [post]
func (h *Handler) Start(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req StartRequest
	if len(c.Body()) > 0 {
		if err := h.validate.BindBody(c, &req); err != nil {
			return err
		}
	}
	res, err := h.service.Start(c.UserContext(), actor, id, req, c.IP(), c.Get(fiber.HeaderUserAgent))
	if err != nil {
		return err
	}
	return response.OK(c, "Pengerjaan dimulai", res)
}

// View godoc
//
//	@Summary		Keadaan pengerjaan
//	@Description	Soal sesuai urutan siswa (tanpa kunci), jawaban tersimpan, deadline, dan jam server. Izin: my_exams.view.
//	@Tags			Pengerjaan Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Attempt ID (UUID)"
//	@Success		200	{object}	response.SuccessBody{data=AttemptView}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/attempts/{id} [get]
func (h *Handler) View(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.View(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// SaveAnswer godoc
//
//	@Summary		Simpan jawaban
//	@Description	Autosave satu jawaban (maks 100 KB). Ditolak setelah deadline + 10 detik atau setelah dikumpulkan (409). Izin: my_exams.view.
//	@Tags			Pengerjaan Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id				path		string				true	"Attempt ID (UUID)"
//	@Param			examQuestionId	path		string				true	"Exam question ID (UUID)"
//	@Param			body			body		SaveAnswerRequest	true	"Jawaban"
//	@Success		200				{object}	response.SuccessBody{data=SaveAnswerResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/attempts/{id}/answers/{examQuestionId} [put]
func (h *Handler) SaveAnswer(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	eq, err := validator.ParamUUID(c, "examQuestionId")
	if err != nil {
		return err
	}
	var req SaveAnswerRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.SaveAnswer(c.UserContext(), actor, id, eq, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Jawaban tersimpan", res)
}

// Submit godoc
//
//	@Summary		Kumpulkan pengerjaan
//	@Description	Mengakhiri pengerjaan lalu mengantrikan penilaian. Izin: my_exams.view.
//	@Tags			Pengerjaan Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Attempt ID (UUID)"
//	@Success		200	{object}	response.SuccessBody{data=AttemptSummary}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Failure		409	{object}	response.ErrorBody
//	@Router			/attempts/{id}/submit [post]
func (h *Handler) Submit(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Submit(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Pengerjaan berhasil dikumpulkan", res)
}

// Result godoc
//
//	@Summary		Hasil pengerjaan
//	@Description	Skor sesuai result_visibility ("menunggu penilaian" bila belum selesai dinilai); pembahasan sesuai review_visibility. Izin: my_exams.view.
//	@Tags			Pengerjaan Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Attempt ID (UUID)"
//	@Success		200	{object}	response.SuccessBody{data=ResultView}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/attempts/{id}/result [get]
func (h *Handler) Result(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Result(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// ForceSubmit godoc
//
//	@Summary		Kumpulkan paksa
//	@Description	Pengawas mengumpulkan pengerjaan yang berjalan (submit_reason forced). Izin: exam_monitor.update.
//	@Tags			Pengawasan Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Attempt ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=AttemptSummary}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/attempts/{id}/force-submit [post]
func (h *Handler) ForceSubmit(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.service.ForceSubmit(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Pengerjaan dikumpulkan paksa", res)
}

// Void godoc
//
//	@Summary		Batalkan pengerjaan
//	@Description	Pengerjaan ditandai voided (jawaban tetap tersimpan, alasan dan pelaku dicatat) dan siswa mendapat satu kesempatan tambahan. Izin: exam_monitor.update.
//	@Tags			Pengawasan Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Attempt ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		VoidRequest	true	"Data"
//	@Success		200			{object}	response.SuccessBody{data=AttemptSummary}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/attempts/{id}/void [post]
func (h *Handler) Void(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c, "id")
	if err != nil {
		return err
	}
	var req VoidRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Void(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Pengerjaan dibatalkan", res)
}

// ExtraTime godoc
//
//	@Summary		Tambah waktu
//	@Description	Menambah waktu peserta; deadline pengerjaan berjalan diperbarui. Izin: exam_monitor.update.
//	@Tags			Pengawasan Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Attempt ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		ExtraTimeRequest	true	"Data"
//	@Success		200			{object}	response.SuccessBody{data=AttemptSummary}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/attempts/{id}/extra-time [patch]
func (h *Handler) ExtraTime(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c, "id")
	if err != nil {
		return err
	}
	var req ExtraTimeRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.ExtraTime(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Waktu berhasil ditambah", res)
}

// Queue godoc
//
//	@Summary		Antrian penilaian
//	@Description	Jawaban berstatus pending atau needs_review pada pengerjaan yang sudah dikumpulkan, beserta soal dan kunci. Wajib schedule_id atau exam_question_id. Hanya untuk penilai karena memuat kunci. Izin: exam_results.update.
//	@Tags			Penilaian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id			query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			schedule_id			query		string	false	"Filter jadwal"
//	@Param			exam_question_id	query		string	false	"Filter soal paket"
//	@Param			page				query		int		false	"Nomor halaman"					default(1)
//	@Param			limit				query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200					{object}	response.SuccessBody{data=[]QueueItem,meta=pagination.Meta}
//	@Failure		400					{object}	response.ErrorBody
//	@Failure		401					{object}	response.ErrorBody
//	@Failure		403					{object}	response.ErrorBody
//	@Failure		422					{object}	response.ErrorBody
//	@Router			/grading/queue [get]
func (h *Handler) Queue(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q := QueueQuery{}
	if q.SchoolID, err = validator.QueryUUID(c, "school_id"); err != nil {
		return err
	}
	if q.ScheduleID, err = validator.QueryUUID(c, "schedule_id"); err != nil {
		return err
	}
	if q.ExamQuestionID, err = validator.QueryUUID(c, "exam_question_id"); err != nil {
		return err
	}
	p := pagination.FromQuery(c)
	q.Page, q.Limit = p.Page, p.Limit
	items, meta, err := h.service.Queue(c.UserContext(), actor, q)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

// Score godoc
//
//	@Summary		Skor guru
//	@Description	Mengisi manual_score (menimpa skor otomatis) dari score atau nilai per kriteria rubrik, beserta umpan balik; total pengerjaan dihitung ulang. Izin: exam_results.update.
//	@Tags			Penilaian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			attemptId		path		string			true	"Attempt ID (UUID)"
//	@Param			examQuestionId	path		string			true	"Exam question ID (UUID)"
//	@Param			school_id		query		string			false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body			body		ScoreRequest	true	"Skor"
//	@Success		200				{object}	response.SuccessBody{data=ScoreResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/answers/{attemptId}/{examQuestionId}/score [put]
func (h *Handler) Score(c *fiber.Ctx) error {
	actor, school, attemptID, err := actorSchoolAndID(c, "attemptId")
	if err != nil {
		return err
	}
	eq, err := validator.ParamUUID(c, "examQuestionId")
	if err != nil {
		return err
	}
	var req ScoreRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Score(c.UserContext(), actor, school, attemptID, eq, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Skor berhasil disimpan", res)
}

// Regrade godoc
//
//	@Summary		Koreksi kunci dan nilai ulang
//	@Description	Mengarahkan soal paket ke versi pengganti (konten identik, hanya kunci/penilaian berbeda; selain itu 409) lalu menilai ulang semua jawaban soal itu di semua jadwal. Kosongkan question_version_id untuk menilai ulang saja. Izin: exam_results.update.
//	@Tags			Penilaian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string			true	"Exam question ID (UUID)"
//	@Param			school_id	query		string			false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		RegradeRequest	false	"Versi pengganti"
//	@Success		200			{object}	response.SuccessBody{data=RegradeResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exam-questions/{id}/regrade [post]
func (h *Handler) Regrade(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c, "id")
	if err != nil {
		return err
	}
	var req RegradeRequest
	if len(c.Body()) > 0 {
		if err := h.validate.BindBody(c, &req); err != nil {
			return err
		}
	}
	res, err := h.service.Regrade(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Nilai ulang selesai", res)
}

// Analysis godoc
//
//	@Summary		Analisis butir soal
//	@Description	Sebaran pilihan (pilihan ganda), indeks kesukaran, dan jumlah yang tidak menjawab dari pengerjaan yang sudah dikumpulkan. Izin: exam_results.view.
//	@Tags			Penilaian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Exam question ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=AnalysisResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/exam-questions/{id}/analysis [get]
func (h *Handler) Analysis(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.service.Analysis(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

func actorAndID(c *fiber.Ctx) (identity.Identity, uuid.UUID, error) {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return actor, uuid.Nil, err
	}
	id, err := validator.ParamUUID(c, "id")
	return actor, id, err
}

func actorSchoolAndID(c *fiber.Ctx, param string) (identity.Identity, *uuid.UUID, uuid.UUID, error) {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return actor, nil, uuid.Nil, err
	}
	school, err := validator.QueryUUID(c, "school_id")
	if err != nil {
		return actor, nil, uuid.Nil, err
	}
	id, err := validator.ParamUUID(c, param)
	return actor, school, id, err
}
