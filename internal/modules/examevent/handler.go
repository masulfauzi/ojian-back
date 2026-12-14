package examevent

import (
	"slices"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul examevent.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

var statuses = []string{StatusDraft, StatusAwaitingPayment, StatusActive, StatusClosed, StatusCancelled}

// List godoc
//
//	@Summary		Daftar event ujian
//	@Description	Event ujian sekolah, tanggal mulai terbaru dulu. Izin: exam_events.view.
//	@Tags			Event Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id	query		string	false	"Filter semester"
//	@Param			status		query		string	false	"draft | awaiting_payment | active | closed | cancelled"
//	@Param			category	query		string	false	"midterm | final | school_exam | tryout | other"
//	@Param			search		query		string	false	"Cari nama event"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]EventResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exam-events [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	semester, err := validator.QueryUUID(c, "semester_id")
	if err != nil {
		return err
	}
	q := ListQuery{SchoolID: school, SemesterID: semester, Status: c.Query("status"), Category: c.Query("category"),
		Search: c.Query("search")}
	if q.Status != "" && !slices.Contains(statuses, q.Status) {
		return apperror.Validation([]apperror.FieldError{{Field: "status",
			Message: "harus draft, awaiting_payment, active, closed, atau cancelled"}})
	}
	if q.Category != "" && !slices.Contains(Categories, q.Category) {
		return apperror.Validation([]apperror.FieldError{{Field: "category",
			Message: "harus midterm, final, school_exam, tryout, atau other"}})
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
//	@Summary		Buat event ujian
//	@Description	Event draft (gratis): nama, jenis, semester, rentang tanggal (maks. 31 hari, di dalam semester), dan kelas sasaran. Hanya pengguna sekolah. Izin: exam_events.create.
//	@Tags			Event Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		EventRequest	true	"Data event"
//	@Success		201		{object}	response.SuccessBody{data=EventResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		422		{object}	response.ErrorBody
//	@Router			/exam-events [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req EventRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Event ujian berhasil dibuat", res)
}

// Get godoc
//
//	@Summary		Detail event ujian
//	@Description	Beserta kelas sasaran dan ringkasan (jumlah kelas, siswa aktif, peserta terdaftar/dibayar, jadwal, perkiraan tagihan). Izin: exam_events.view.
//	@Tags			Event Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Event ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=EventResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/exam-events/{id} [get]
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
//	@Summary		Ubah event ujian
//	@Description	Draft: semua data. Aktif: nama dan tanggal (selama belum ada jadwal yang dimulai, tetap maks. 31 hari). Menunggu pembayaran: nama saja. Jenis, semester, dan kelas sasaran terkunci setelah diajukan. Izin: exam_events.update.
//	@Tags			Event Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string			true	"Event ID (UUID)"
//	@Param			school_id	query		string			false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		EventRequest	true	"Data event"
//	@Success		200			{object}	response.SuccessBody{data=EventResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exam-events/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req EventRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Event ujian berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus event ujian draft
//	@Description	Hanya event draft; event yang sudah diajukan dibatalkan lewat /cancel. Izin: exam_events.delete.
//	@Tags			Event Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Event ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-events/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Event ujian berhasil dihapus", nil)
}

// Students godoc
//
//	@Summary		Peserta event ujian
//	@Description	Siswa yang terdaftar (dan ditagih) sebagai peserta event: snapshot saat diajukan ditambah peserta tambahan. Jadwal ujian hanya dapat memuat siswa dari daftar ini. Izin: exam_events.view.
//	@Tags			Event Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Event ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=[]StudentResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/exam-events/{id}/students [get]
func (h *Handler) Students(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Students(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Submit godoc
//
//	@Summary		Ajukan event ujian
//	@Description	Draft → awaiting_payment. Tanggal mulai tidak boleh lewat. Siswa aktif kelas sasaran dicatat sebagai peserta (snapshot), harga per peserta (paket ujian aktif) dikunci, dan invoice exam_event diterbitkan (peserta × harga); event aktif setelah invoice lunas. Jatah trial (sekolah baru, maks. 50 peserta): invoice Rp0 langsung lunas dan event langsung aktif. Event yang belum dibayar sampai ends_on lewat dibatalkan otomatis. Izin: exam_events.update.
//	@Tags			Event Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Event ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=EventResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/exam-events/{id}/submit [post]
func (h *Handler) Submit(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Submit(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Event ujian berhasil diajukan", res)
}

// Cancel godoc
//
//	@Summary		Batalkan event ujian
//	@Description	Hanya event draft atau yang menunggu pembayaran (tagihannya ikut dibatalkan). Izin: exam_events.update.
//	@Tags			Event Ujian
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Event ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=EventResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-events/{id}/cancel [post]
func (h *Handler) Cancel(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Cancel(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Event ujian berhasil dibatalkan", res)
}

// RequestParticipants godoc
//
//	@Summary		Minta peserta tambahan
//	@Description	Untuk event aktif: siswa aktif yang belum menjadi peserta (mis. pindahan, kelas terlupa). Diterbitkan invoice exam_event_addon (harga per peserta = harga terkunci event); siswa menjadi peserta setelah invoice ditandai lunas. Siswa yang sudah ada di invoice tambahan lain yang belum lunas ditolak. Izin: exam_events.update.
//	@Tags			Event Ujian
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string					true	"Event ID (UUID)"
//	@Param			school_id	query		string					false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		AddParticipantsRequest	true	"Siswa"
//	@Success		201			{object}	response.SuccessBody{data=AddonResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/exam-events/{id}/participants [post]
func (h *Handler) RequestParticipants(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req AddParticipantsRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.RequestParticipants(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Invoice peserta tambahan diterbitkan", res)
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
