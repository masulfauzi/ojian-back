package teachingschedule

import (
	"strconv"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul teachingschedule (route /schedules).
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

func (h *Handler) list(c *fiber.Ctx, mine bool) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	q := ListQuery{SchoolID: school}
	q.SemesterID, q.Header = semester(c)
	if q.TeacherID, err = validator.QueryUUID(c, "teacher_id"); err != nil {
		return err
	}
	if q.ClassID, err = validator.QueryUUID(c, "class_id"); err != nil {
		return err
	}
	if raw := c.Query("day_of_week"); raw != "" {
		d, err := strconv.Atoi(raw)
		if err != nil || d < 1 || d > 7 {
			return apperror.Validation([]apperror.FieldError{{Field: "day_of_week", Message: "harus 1 (Senin) sampai 7 (Minggu)"}})
		}
		q.DayOfWeek = int16(d)
	}
	res, err := h.service.List(c.UserContext(), actor, q, mine)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

func (h *Handler) generate(c *fiber.Ctx, mine, apply bool) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	var req GenerateRequest
	if len(c.Body()) > 0 {
		if err := h.validate.BindBody(c, &req); err != nil {
			return err
		}
	}
	if req.SchoolID == nil {
		req.SchoolID = school
	}
	if mine {
		req.TeacherIDs = nil
	}
	sq, sh := semester(c)
	if !apply {
		res, err := h.service.Preview(c.UserContext(), actor, req, mine, sq, sh)
		if err != nil {
			return err
		}
		return response.OK(c, "OK", res)
	}
	res, err := h.service.Generate(c.UserContext(), actor, req, mine, sq, sh)
	if err != nil {
		return err
	}
	return response.OK(c, "Jadwal berhasil dibentuk dari jurnal", res)
}

func (h *Handler) create(c *fiber.Ctx, mine bool) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	var req SlotRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	if mine {
		req.TeacherID = nil
	}
	sq, sh := semester(c)
	res, err := h.service.Create(c.UserContext(), actor, school, req, mine, sq, sh)
	if err != nil {
		return err
	}
	return response.Created(c, "Slot jadwal berhasil ditambahkan", res)
}

func (h *Handler) update(c *fiber.Ctx, mine bool) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req UpdateSlotRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, school, id, req, mine)
	if err != nil {
		return err
	}
	return response.OK(c, "Slot jadwal berhasil diperbarui", res)
}

func (h *Handler) remove(c *fiber.Ctx, mine bool) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, school, id, mine); err != nil {
		return err
	}
	return response.OK(c, "Slot jadwal berhasil dihapus", nil)
}

// Mine godoc
//
//	@Summary		Jadwal mengajar saya
//	@Description	Jadwal guru yang login pada semester kerja. Izin: my_schedule.view.
//	@Tags			Jadwal Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=ListResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Router			/schedules/me [get]
func (h *Handler) Mine(c *fiber.Ctx) error { return h.list(c, true) }

// PreviewMine godoc
//
//	@Summary		Pratinjau jadwal dari jurnal saya
//	@Description	Menghitung jadwal dari pola jurnal tanpa menyimpan: sesi bersambung digabung, pola dengan occurrences < min_occurrences ditolak (below_threshold), bentrok diselesaikan per hari (conflict / conflict_with_manual). Izin: my_schedule.view.
//	@Tags			Jadwal Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			body			body		GenerateRequest	false	"Data"
//	@Success		200				{object}	response.SuccessBody{data=PreviewResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Router			/schedules/me/generate/preview [post]
func (h *Handler) PreviewMine(c *fiber.Ctx) error { return h.generate(c, true, false) }

// GenerateMine godoc
//
//	@Summary		Bentuk jadwal saya dari jurnal
//	@Description	Mengganti slot generated yang tidak terkunci; slot manual dan terkunci dipertahankan. Izin: my_schedule.create.
//	@Tags			Jadwal Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			body			body		GenerateRequest	false	"Data"
//	@Success		200				{object}	response.SuccessBody{data=GenerateResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Router			/schedules/me/generate [post]
func (h *Handler) GenerateMine(c *fiber.Ctx) error { return h.generate(c, true, true) }

// CreateMine godoc
//
//	@Summary		Tambah slot jadwal saya
//	@Description	Slot manual (source manual). Beririsan: SCHEDULE_OVERLAP (409). Izin: my_schedule.create.
//	@Tags			Jadwal Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			body			body		SlotRequest	true	"Data"
//	@Success		201				{object}	response.SuccessBody{data=SlotResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/schedules/me [post]
func (h *Handler) CreateMine(c *fiber.Ctx) error { return h.create(c, true) }

// UpdateMine godoc
//
//	@Summary		Ubah atau kunci slot jadwal saya
//	@Description	Mengubah kelas/mapel/hari/jam menjadikan slot manual; hanya mengubah is_locked mempertahankan sumbernya. Slot milik guru lain 404. Izin: my_schedule.update.
//	@Tags			Jadwal Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id				path		string	true	"Schedule ID (UUID)"
//	@Param			body			body		UpdateSlotRequest	true	"Data"
//	@Success		200				{object}	response.SuccessBody{data=SlotResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/schedules/me/{id} [put]
func (h *Handler) UpdateMine(c *fiber.Ctx) error { return h.update(c, true) }

// DeleteMine godoc
//
//	@Summary		Hapus slot jadwal saya
//	@Description	Izin: my_schedule.delete.
//	@Tags			Jadwal Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id				path		string	true	"Schedule ID (UUID)"
//	@Success		200				{object}	response.SuccessBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Router			/schedules/me/{id} [delete]
func (h *Handler) DeleteMine(c *fiber.Ctx) error { return h.remove(c, true) }

// List godoc
//
//	@Summary		Jadwal guru
//	@Description	Jadwal semua guru pada semester kerja, filter teacher_id, class_id, day_of_week. Izin: teaching_schedules.view.
//	@Tags			Jadwal Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			teacher_id		query		string	false	"Filter guru"
//	@Param			class_id		query		string	false	"Filter kelas"
//	@Param			day_of_week		query		int		false	"1 Senin ... 7 Minggu"
//	@Success		200				{object}	response.SuccessBody{data=ListResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Router			/schedules [get]
func (h *Handler) List(c *fiber.Ctx) error { return h.list(c, false) }

// Preview godoc
//
//	@Summary		Pratinjau jadwal dari jurnal (admin)
//	@Description	teacher_ids kosong = semua guru yang punya jurnal. Izin: teaching_schedules.view.
//	@Tags			Jadwal Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			body			body		GenerateRequest	false	"Data"
//	@Success		200				{object}	response.SuccessBody{data=PreviewResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Router			/schedules/generate/preview [post]
func (h *Handler) Preview(c *fiber.Ctx) error { return h.generate(c, false, false) }

// Generate godoc
//
//	@Summary		Bentuk jadwal dari jurnal (admin)
//	@Description	Per guru dalam transaksi dengan advisory lock; slot manual dan terkunci dipertahankan. Izin: teaching_schedules.create.
//	@Tags			Jadwal Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			body			body		GenerateRequest	false	"Data"
//	@Success		200				{object}	response.SuccessBody{data=GenerateResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Router			/schedules/generate [post]
func (h *Handler) Generate(c *fiber.Ctx) error { return h.generate(c, false, true) }

// Create godoc
//
//	@Summary		Tambah slot jadwal (admin)
//	@Description	teacher_id wajib dan harus memegang role teacher. Izin: teaching_schedules.create.
//	@Tags			Jadwal Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			body			body		SlotRequest	true	"Data"
//	@Success		201				{object}	response.SuccessBody{data=SlotResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/schedules [post]
func (h *Handler) Create(c *fiber.Ctx) error { return h.create(c, false) }

// Update godoc
//
//	@Summary		Ubah slot jadwal (admin)
//	@Description	Izin: teaching_schedules.update.
//	@Tags			Jadwal Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id				path		string	true	"Schedule ID (UUID)"
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body			body		UpdateSlotRequest	true	"Data"
//	@Success		200				{object}	response.SuccessBody{data=SlotResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/schedules/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error { return h.update(c, false) }

// Delete godoc
//
//	@Summary		Hapus slot jadwal (admin)
//	@Description	Izin: teaching_schedules.delete.
//	@Tags			Jadwal Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id				path		string	true	"Schedule ID (UUID)"
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200				{object}	response.SuccessBody
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Router			/schedules/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error { return h.remove(c, false) }

// ClassSchedule godoc
//
//	@Summary		Jadwal per kelas
//	@Description	Jadwal semua guru untuk satu kelas pada semester kerja, dikelompokkan per hari. Dua guru pada jam yang sama ditampilkan apa adanya. Izin: teaching_schedules.view.
//	@Tags			Jadwal Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			classId			path		string	true	"Class ID (UUID)"
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=ClassScheduleResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Router			/schedules/class/{classId} [get]
func (h *Handler) ClassSchedule(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	classID, err := validator.ParamUUID(c, "classId")
	if err != nil {
		return err
	}
	sq, sh := semester(c)
	res, err := h.service.ClassSchedule(c.UserContext(), actor, school, classID, sq, sh)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}
