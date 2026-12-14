package schedule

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

// Handler adalah lapisan HTTP modul schedule (jadwal, peserta, token, pemantauan, hasil).
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// List godoc
//
//	@Summary		Daftar jadwal ujian
//	@Description	Jadwal sekolah, terbaru dulu. Waktu ditampilkan menurut zona waktu sekolah. Izin: exam_schedules.view.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			exam_id			query		string	false	"Filter paket"
//	@Param			exam_event_id	query		string	false	"Filter event ujian"
//	@Param			semester_id		query		string	false	"Filter semester"
//	@Param			status		query		string	false	"draft | published | cancelled"
//	@Param			search		query		string	false	"Cari judul jadwal atau paket"
//	@Param			mine		query		bool	false	"Hanya jadwal buatan saya"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]ScheduleResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/exam-schedules [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	exam, err := validator.QueryUUID(c, "exam_id")
	if err != nil {
		return err
	}
	event, err := validator.QueryUUID(c, "exam_event_id")
	if err != nil {
		return err
	}
	semester, err := validator.QueryUUID(c, "semester_id")
	if err != nil {
		return err
	}
	q := ListQuery{SchoolID: school, ExamID: exam, ExamEventID: event, SemesterID: semester, Status: c.Query("status"), Search: c.Query("search")}
	switch q.Status {
	case "", StatusDraft, StatusPublished, StatusCancelled:
	default:
		return apperror.Validation([]apperror.FieldError{{Field: "status", Message: "harus draft, published, atau cancelled"}})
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

// Create godoc
//
//	@Summary		Buat jadwal ujian
//	@Description	Jadwal draft untuk paket yang sudah dipublikasikan, di dalam event ujian aktif (waktu dalam rentang tanggal event, zona waktu sekolah; semester mengikuti event). Waktu RFC 3339 dengan zona waktu. Izin: exam_schedules.create.
//	@Tags			Jadwal Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		ScheduleRequest	true	"Data jadwal"
//	@Success		201		{object}	response.SuccessBody{data=ScheduleResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Failure		422		{object}	response.ErrorBody
//	@Router			/exam-schedules [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req ScheduleRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Jadwal ujian berhasil dibuat", res)
}

// Get godoc
//
//	@Summary		Detail jadwal ujian
//	@Description	Beserta kelas target. Izin: exam_schedules.view.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=ScheduleResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id} [get]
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

// Update godoc
//
//	@Summary		Ubah jadwal ujian
//	@Description	Setelah ada pengerjaan: starts_at, durasi, pengacakan, dan token_enabled dikunci; ends_at hanya diperpanjang; max_attempts hanya dinaikkan. Paket dan event tidak dapat diganti setelah publikasi. Event harus aktif; waktu tetap dalam rentang event. Izin: exam_schedules.update.
//	@Tags			Jadwal Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		ScheduleRequest	true	"Data"
//	@Success		200			{object}	response.SuccessBody{data=ScheduleResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req ScheduleRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Jadwal ujian berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus jadwal ujian
//	@Description	Hanya jadwal draft (hapus permanen). Jadwal yang sudah dipublikasikan dibatalkan saja. Izin: exam_schedules.delete.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Jadwal ujian berhasil dihapus", nil)
}

// SetClasses godoc
//
//	@Summary		Atur kelas target
//	@Description	Mengganti kelas target; kelas harus termasuk kelas sasaran event. Balasan menyertakan peringatan jadwal lain yang bentrok. Izin: exam_schedules.update.
//	@Tags			Jadwal Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		ClassesRequest	true	"Data"
//	@Success		200			{object}	response.SuccessBody{data=ClassesResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/classes [put]
func (h *Handler) SetClasses(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req ClassesRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.SetClasses(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Kelas target berhasil diperbarui", res)
}

// Participants godoc
//
//	@Summary		Daftar peserta
//	@Description	Jadwal draft: pratinjau dari kelas target (preview=true) ditambah peserta manual. Izin: exam_schedules.view.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=[]ParticipantResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/participants [get]
func (h *Handler) Participants(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Participants(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// AddParticipant godoc
//
//	@Summary		Tambah peserta manual
//	@Description	Siswa aktif yang sudah menjadi peserta event (susulan, pindahan); bila belum, 422 PARTICIPANT_NOT_REGISTERED. Peserta yang dikecualikan diaktifkan kembali. Izin: exam_schedules.update.
//	@Tags			Jadwal Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		AddParticipantRequest	true	"Data"
//	@Success		201			{object}	response.SuccessBody{data=ParticipantResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/participants [post]
func (h *Handler) AddParticipant(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req AddParticipantRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.AddParticipant(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Peserta berhasil ditambahkan", res)
}

// UpdateParticipant godoc
//
//	@Summary		Ubah peserta
//	@Description	Tambahan waktu (ikut memperbarui deadline pengerjaan berjalan), tambahan kesempatan, status eligible/excluded, catatan. Izin: exam_schedules.update.
//	@Tags			Jadwal Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			studentId	path		string	true	"Student ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		UpdateParticipantRequest	true	"Data"
//	@Success		200			{object}	response.SuccessBody{data=ParticipantResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/participants/{studentId} [patch]
func (h *Handler) UpdateParticipant(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	studentID, err := validator.ParamUUID(c, "studentId")
	if err != nil {
		return err
	}
	var req UpdateParticipantRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdateParticipant(c.UserContext(), actor, school, id, studentID, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Peserta berhasil diperbarui", res)
}

// SyncParticipants godoc
//
//	@Summary		Sinkronkan peserta
//	@Description	Menambah siswa baru dari kelas target yang sudah menjadi peserta event (jadwal yang sudah dipublikasikan); unregistered = siswa yang dilewati karena belum terdaftar di event. Izin: exam_schedules.update.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=SyncResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/participants/sync [post]
func (h *Handler) SyncParticipants(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.SyncParticipants(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Peserta berhasil disinkronkan", res)
}

// Publish godoc
//
//	@Summary		Publikasikan jadwal
//	@Description	Event harus aktif (409 EXAM_EVENT_NOT_ACTIVE). Membentuk peserta dari kelas target (hanya siswa yang terdaftar di event). Jadwal tanpa peserta ditolak. Izin: exam_schedules.update.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=ScheduleResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/publish [post]
func (h *Handler) Publish(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Publish(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Jadwal ujian berhasil dipublikasikan", res)
}

// Cancel godoc
//
//	@Summary		Batalkan jadwal
//	@Description	Siswa tidak dapat lagi memulai pengerjaan; data pengerjaan tetap tersimpan. Izin: exam_schedules.update.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=ScheduleResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/cancel [post]
func (h *Handler) Cancel(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Cancel(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Jadwal ujian berhasil dibatalkan", res)
}

// Extend godoc
//
//	@Summary		Perpanjang jadwal
//	@Description	Memperpanjang ends_at (event aktif, tetap dalam rentang event); deadline pengerjaan berjalan dihitung ulang. Izin: exam_schedules.update.
//	@Tags			Jadwal Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		ExtendRequest	true	"Data"
//	@Success		200			{object}	response.SuccessBody{data=ScheduleResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/extend [post]
func (h *Handler) Extend(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req ExtendRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Extend(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Jadwal ujian berhasil diperpanjang", res)
}

// Remedial godoc
//
//	@Summary		Buat jadwal remedial
//	@Description	Jadwal draft kategori remedial pada event yang sama (event aktif, waktu dalam rentang event) dengan peserta siswa yang nilai terbaiknya di bawah batas (default KKM) atau belum mengerjakan. Izin: exam_schedules.create.
//	@Tags			Jadwal Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		RemedialRequest	true	"Data"
//	@Success		201			{object}	response.SuccessBody{data=ScheduleResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/remedial [post]
func (h *Handler) Remedial(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req RemedialRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Remedial(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Jadwal remedial berhasil dibuat", res)
}

// Token godoc
//
//	@Summary		Token ujian saat ini
//	@Description	Token yang berlaku dan sisa detik sebelum berganti. Izin: exam_monitor.view.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=TokenResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/token [get]
func (h *Handler) Token(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Token(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// RegenerateToken godoc
//
//	@Summary		Buat token baru
//	@Description	Mengganti rahasia token; siswa yang sudah mulai tidak terpengaruh. Izin: exam_monitor.update.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=TokenResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/token/regenerate [post]
func (h *Handler) RegenerateToken(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.RegenerateToken(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Token berhasil diganti", res)
}

// Monitor godoc
//
//	@Summary		Pemantauan peserta
//	@Description	Keadaan tiap peserta: belum mulai, mengerjakan, selesai, beserta jumlah soal terjawab. Izin: exam_monitor.view.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=MonitorResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/monitor [get]
func (h *Handler) Monitor(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Monitor(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Results godoc
//
//	@Summary		Rekap nilai
//	@Description	Satu baris per siswa sesuai score_policy, beserta kelulusan terhadap KKM. Izin: exam_results.view.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=ResultsResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/results [get]
func (h *Handler) Results(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Results(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// PublishResults godoc
//
//	@Summary		Publikasikan hasil
//	@Description	Mengisi results_published_at (untuk result_visibility manual). Izin: exam_results.update.
//	@Tags			Jadwal Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Schedule ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=ScheduleResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-schedules/{id}/results/publish [post]
func (h *Handler) PublishResults(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.PublishResults(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Hasil ujian berhasil dipublikasikan", res)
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
