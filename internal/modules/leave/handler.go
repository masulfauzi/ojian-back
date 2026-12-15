package leave

import (
	"context"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul leave (izin dan sakit).
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// Mine godoc
//
//	@Summary		Izin saya
//	@Description	Daftar izin milik siswa yang login, terbaru dulu. Izin: my_leaves.view.
//	@Tags			Izin Siswa
//	@Produce		json
//	@Security		BearerAuth
//	@Param			page	query		int	false	"Nomor halaman"					default(1)
//	@Param			limit	query		int	false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200		{object}	response.SuccessBody{data=[]LeaveResponse,meta=pagination.Meta}
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/leaves/me [get]
func (h *Handler) Mine(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	p := pagination.FromQuery(c)
	items, meta, err := h.service.Mine(c.UserContext(), actor, p.Page, p.Limit)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

// Create godoc
//
//	@Summary		Ajukan izin atau sakit
//	@Description	Unggah bukti dulu lewat POST /media (purpose=leave_proof), lalu kirim media_ids (maks 3). Rentang harus memuat hari sekolah, tidak melebihi leave_max_days, dan tidak lebih mundur dari leave_backdate_days. Kode error: LEAVE_NO_SCHOOL_DAY, LEAVE_RANGE_TOO_LONG, LEAVE_BACKDATE_EXCEEDED, LEAVE_PROOF_REQUIRED (422); LEAVE_OVERLAP (409). Izin: my_leaves.create.
//	@Tags			Izin Siswa
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		CreateRequest	true	"Pengajuan izin"
//	@Success		201		{object}	response.SuccessBody{data=LeaveResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Failure		422		{object}	response.ErrorBody
//	@Router			/leaves [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req CreateRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Izin berhasil diajukan", res)
}

// List godoc
//
//	@Summary		Antrean dan riwayat izin
//	@Description	Status pending diurutkan dari yang paling lama diajukan. Izin: attendance_leaves.view.
//	@Tags			Persetujuan Izin
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			status		query		string	false	"pending | approved | rejected | cancelled"
//	@Param			class_id	query		string	false	"Filter kelas"
//	@Param			search		query		string	false	"Cari nama atau NIS"
//	@Param			date_from	query		string	false	"Izin yang berakhir pada/sesudah tanggal ini (YYYY-MM-DD)"
//	@Param			date_to		query		string	false	"Izin yang mulai pada/sebelum tanggal ini (YYYY-MM-DD)"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]LeaveResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/leaves [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	class, err := validator.QueryUUID(c, "class_id")
	if err != nil {
		return err
	}
	p := pagination.FromQuery(c)
	items, meta, err := h.service.List(c.UserContext(), actor, ListQuery{SchoolID: school, Status: c.Query("status"),
		ClassID: class, Search: c.Query("search"), DateFrom: c.Query("date_from"), DateTo: c.Query("date_to"),
		Page: p.Page, Limit: p.Limit})
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

// Get godoc
//
//	@Summary		Detail izin
//	@Description	Siswa hanya izin miliknya; admin presensi semua izin di sekolahnya. Izin: my_leaves.view atau attendance_leaves.view.
//	@Tags			Izin Siswa
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Leave ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=LeaveResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/leaves/{id} [get]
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

// FileURL godoc
//
//	@Summary		URL berkas bukti izin
//	@Description	URL bertanda tangan berumur pendek; PDF dipaksa diunduh (Content-Disposition: attachment). Izin: my_leaves.view (pemilik) atau attendance_leaves.view.
//	@Tags			Izin Siswa
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Leave ID (UUID)"
//	@Param			mediaId		path		string	true	"Media ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=FileURLResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/leaves/{id}/files/{mediaId} [get]
func (h *Handler) FileURL(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	mediaID, err := validator.ParamUUID(c, "mediaId")
	if err != nil {
		return err
	}
	res, err := h.service.FileURL(c.UserContext(), actor, school, id, mediaID)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Cancel godoc
//
//	@Summary		Batalkan izin saya
//	@Description	Hanya izin milik sendiri yang masih pending (LEAVE_NOT_PENDING 409). Izin: my_leaves.update.
//	@Tags			Izin Siswa
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Leave ID (UUID)"
//	@Success		200	{object}	response.SuccessBody{data=LeaveResponse}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Failure		409	{object}	response.ErrorBody
//	@Router			/leaves/{id}/cancel [post]
func (h *Handler) Cancel(c *fiber.Ctx) error {
	actor, _, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.Cancel(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Izin berhasil dibatalkan", res)
}

// Approve godoc
//
//	@Summary		Setujui izin
//	@Description	Mewujudkan presensi izin/sakit untuk setiap hari sekolah dalam rentang (hari yang sudah hadir/terlambat tidak diubah); applied_days = jumlah hari yang diwujudkan. Izin yang sudah diputuskan: LEAVE_NOT_PENDING (409). Izin: attendance_leaves.update.
//	@Tags			Persetujuan Izin
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string			true	"Leave ID (UUID)"
//	@Param			school_id	query		string			false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		DecisionRequest	false	"Catatan (opsional)"
//	@Success		200			{object}	response.SuccessBody{data=LeaveResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/leaves/{id}/approve [post]
func (h *Handler) Approve(c *fiber.Ctx) error {
	return h.decide(c, h.service.Approve, "Izin disetujui")
}

// Reject godoc
//
//	@Summary		Tolak izin
//	@Description	note wajib. Tidak mengubah data presensi. Izin: attendance_leaves.update.
//	@Tags			Persetujuan Izin
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string			true	"Leave ID (UUID)"
//	@Param			school_id	query		string			false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		DecisionRequest	true	"Alasan penolakan"
//	@Success		200			{object}	response.SuccessBody{data=LeaveResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/leaves/{id}/reject [post]
func (h *Handler) Reject(c *fiber.Ctx) error {
	return h.decide(c, h.service.Reject, "Izin ditolak")
}

// Revoke godoc
//
//	@Summary		Batalkan izin yang sudah disetujui
//	@Description	note wajib. Hari yang sudah ditutup menjadi alpa, hari yang belum ditutup atau sebelum siswa wajib presensi dihapus. Izin: attendance_leaves.update.
//	@Tags			Persetujuan Izin
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string			true	"Leave ID (UUID)"
//	@Param			school_id	query		string			false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		DecisionRequest	true	"Alasan pembatalan"
//	@Success		200			{object}	response.SuccessBody{data=LeaveResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/leaves/{id}/revoke [post]
func (h *Handler) Revoke(c *fiber.Ctx) error {
	return h.decide(c, h.service.Revoke, "Izin dibatalkan")
}

type decision func(ctx context.Context, actor identity.Identity, school *uuid.UUID, id uuid.UUID, req DecisionRequest) (*LeaveResponse, error)

func (h *Handler) decide(c *fiber.Ctx, fn decision, msg string) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req DecisionRequest
	if len(c.Body()) > 0 {
		if err := h.validate.BindBody(c, &req); err != nil {
			return err
		}
	}
	res, err := fn(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, msg, res)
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
