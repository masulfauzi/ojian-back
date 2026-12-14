package platform

import (
	"strconv"

	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP konsol platform.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// Schools godoc
//
//	@Summary		Daftar sekolah (konsol platform)
//	@Description	Sekolah beserta produk aktif dan masa berlakunya, status trial (administrasi+pembelajaran) dan jatah event ujian gratis, jumlah siswa aktif dan guru aktif, aktivitas terakhir (login terakhir pengguna sekolah), dan total invoice belum lunas. Hanya pengguna platform. Izin: platform_schools.view.
//	@Tags			Platform: Konsol
//	@Produce		json
//	@Security		BearerAuth
//	@Param			search		query		string	false	"Nama, kode, NPSN, atau kota"
//	@Param			is_active	query		bool	false	"Status aktif sekolah"
//	@Param			product		query		string	false	"Punya produk aktif: admin | learning | exam"
//	@Param			trial		query		string	false	"active | expired | none"
//	@Param			has_unpaid	query		bool	false	"Punya invoice belum lunas"
//	@Param			sort		query		string	false	"name (bawaan) | newest | last_activity | unpaid | students"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]SchoolSummary,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/platform/schools [get]
func (h *Handler) Schools(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q := SchoolQuery{Search: c.Query("search"), Product: c.Query("product"), Trial: c.Query("trial"), Sort: c.Query("sort")}
	if q.IsActive, err = queryBool(c, "is_active"); err != nil {
		return err
	}
	if q.HasUnpaid, err = queryBool(c, "has_unpaid"); err != nil {
		return err
	}
	p := pagination.FromQuery(c)
	q.Page, q.Limit = p.Page, p.Limit
	rows, meta, err := h.service.Schools(c.UserContext(), actor, q)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", rows, meta)
}

// School godoc
//
//	@Summary		Detail sekolah (konsol platform)
//	@Description	Ringkasan sekolah, riwayat entitlement, 50 invoice terbaru, ringkasan event ujian (per status dan 10 terbaru), dan pemakaian tahun berjalan (siswa aktif, guru, event tahun ini, peserta ditagih, pembayaran). Izin: platform_schools.view.
//	@Tags			Platform: Konsol
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"ID sekolah"
//	@Success		200	{object}	response.SuccessBody{data=SchoolDetail}
//	@Failure		400	{object}	response.ErrorBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/platform/schools/{id} [get]
func (h *Handler) School(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.service.School(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// UpdateSchool godoc
//
//	@Summary		Aktifkan/nonaktifkan sekolah
//	@Description	Sekolah nonaktif: penggunanya tidak dapat login maupun refresh token (token akses berjalan berakhir sesuai umurnya). Dicatat di audit log (school.activate / school.deactivate); tanpa perubahan tidak dicatat. Izin: platform_schools.update.
//	@Tags			Platform: Konsol
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string				true	"ID sekolah"
//	@Param			body	body		UpdateSchoolRequest	true	"Status dan alasan"
//	@Success		200		{object}	response.SuccessBody{data=SchoolDetail}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Router			/platform/schools/{id} [patch]
func (h *Handler) UpdateSchool(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req UpdateSchoolRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdateSchool(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Status sekolah diperbarui", res)
}

// Dashboard godoc
//
//	@Summary		Dasbor platform
//	@Description	Jumlah sekolah (aktif, nonaktif, trial berjalan), sekolah berbayar per produk (administrasi/pembelajaran: langganan berbayar aktif; ujian: invoice event lunas > Rp0 di semester berjalan), pendapatan lunas bulan ini dan semester ini (Jan–Jun / Jul–Des, WIB) total dan per produk, invoice belum lunas dan jatuh tempo, aktivitas ujian 30 hari ke depan, serta langganan yang berakhir dalam 30 hari. Izin: platform_dashboard.view.
//	@Tags			Platform: Konsol
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.SuccessBody{data=Dashboard}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Router			/platform/dashboard [get]
func (h *Handler) Dashboard(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	res, err := h.service.Dashboard(c.UserContext(), actor)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// ExamCalendar godoc
//
//	@Summary		Kalender ujian lintas sekolah
//	@Description	Event ujian aktif dan menunggu pembayaran semua sekolah yang beririsan dengan rentang tanggal (bawaan hari ini s.d. +30 hari, maksimal 92 hari, WIB), serta perkiraan beban per hari dan per jam untuk perencanaan kapasitas: jumlah peserta eligible dari semua jadwal (bukan batal) yang jendelanya beririsan dengan jam/hari tersebut. Angka per jam adalah batas atas peserta serentak (berdasarkan jendela jadwal). Izin: platform_exam_calendar.view.
//	@Tags			Platform: Konsol
//	@Produce		json
//	@Security		BearerAuth
//	@Param			from	query		string	false	"Dari tanggal (YYYY-MM-DD)"
//	@Param			to		query		string	false	"Sampai tanggal (YYYY-MM-DD, inklusif)"
//	@Success		200		{object}	response.SuccessBody{data=ExamCalendar}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/platform/exam-calendar [get]
func (h *Handler) ExamCalendar(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	res, err := h.service.ExamCalendar(c.UserContext(), actor, c.Query("from"), c.Query("to"))
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

func queryBool(c *fiber.Ctx, key string) (*bool, error) {
	v := c.Query(key)
	if v == "" {
		return nil, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: key, Message: "harus true atau false"}})
	}
	return &b, nil
}
