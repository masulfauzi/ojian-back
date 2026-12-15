package attendance

import (
	"io"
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

// Handler adalah lapisan HTTP modul attendance.
type Handler struct {
	service        *Service
	validate       *validator.Validator
	maxSelfieBytes int64
}

func NewHandler(service *Service, validate *validator.Validator, maxSelfieBytes int64) *Handler {
	return &Handler{service: service, validate: validate, maxSelfieBytes: maxSelfieBytes}
}

// Today godoc
//
//	@Summary		Presensi hari ini
//	@Description	Keadaan hari ini untuk siswa: hari sekolah atau bukan, jendela jam, state (not_school_day | not_open | open | closed | done), presensi, dan izin yang berlaku. Waktu memakai zona waktu sekolah. Izin: my_attendance.view.
//	@Tags			Presensi Siswa
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.SuccessBody{data=TodayResponse}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Router			/attendance/today [get]
func (h *Handler) Today(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	res, err := h.service.Today(c.UserContext(), actor)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// CheckIn godoc
//
//	@Summary		Presensi selfie
//	@Description	Sekali per hari sekolah, status hadir/terlambat ditentukan jam server menurut zona waktu sekolah. Selfie diproses ulang (EXIF dibuang, diperkecil). Lokasi wajib bila geofence aktif. Mengulang setelah berhasil mengembalikan data yang ada dengan already_checked_in = true. Kode error: NOT_SCHOOL_DAY, NO_CLASS, ATTENDANCE_NOT_OPEN, ATTENDANCE_CLOSED, LOCATION_REQUIRED, LOCATION_INACCURATE, OUTSIDE_GEOFENCE, SELFIE_REQUIRED, SELFIE_DUPLICATE, INVALID_IMAGE (422); FILE_TOO_LARGE (413); UNSUPPORTED_FILE_TYPE (415); RATE_LIMITED (429). Izin: my_attendance.create.
//	@Tags			Presensi Siswa
//	@Accept			multipart/form-data
//	@Produce		json
//	@Security		BearerAuth
//	@Param			selfie		formData	file	false	"Foto selfie (JPEG/PNG/WebP), wajib bila require_selfie"
//	@Param			latitude	formData	number	false	"Lintang"
//	@Param			longitude	formData	number	false	"Bujur"
//	@Param			accuracy	formData	number	false	"Akurasi GPS (meter)"
//	@Success		200			{object}	response.SuccessBody{data=CheckInResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		413			{object}	response.ErrorBody
//	@Failure		415			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Failure		429			{object}	response.ErrorBody
//	@Router			/attendance/check-in [post]
func (h *Handler) CheckIn(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	in := CheckInInput{IP: c.IP(), UserAgent: c.Get(fiber.HeaderUserAgent)}
	for field, dst := range map[string]**float64{"latitude": &in.Latitude, "longitude": &in.Longitude, "accuracy": &in.Accuracy} {
		raw := strings.TrimSpace(c.FormValue(field))
		if raw == "" {
			continue
		}
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: field, Message: "harus berupa angka"}})
		}
		*dst = &v
	}
	if fh, err := c.FormFile("selfie"); err == nil {
		if fh.Size > h.maxSelfieBytes {
			return tooLarge(h.maxSelfieBytes)
		}
		f, err := fh.Open()
		if err != nil {
			return apperror.BadRequest("Foto tidak dapat dibaca")
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, h.maxSelfieBytes+1))
		if err != nil {
			return apperror.BadRequest("Foto tidak dapat dibaca")
		}
		if int64(len(data)) > h.maxSelfieBytes {
			return tooLarge(h.maxSelfieBytes)
		}
		in.Selfie, in.SelfieSize = data, fh.Size
	}
	res, err := h.service.CheckIn(c.UserContext(), actor, in)
	if err != nil {
		return err
	}
	msg := "Presensi berhasil dicatat"
	if res.AlreadyCheckedIn {
		msg = "Anda sudah presensi hari ini"
	}
	return response.OK(c, msg, res)
}

// Monthly godoc
//
//	@Summary		Rekap presensi bulanan saya
//	@Description	Setiap hari sekolah pada bulan itu (status null = hari ini dan belum presensi; hari lalu tanpa data dihitung alpa sejak siswa wajib presensi, yaitu sehari setelah sekolah terdaftar, siswa didata, dan siswa masuk kelas, mana yang paling akhir; hari lalu sebelum itu tanpa data tidak ditampilkan dan tidak dihitung) beserta ringkasan dan persentase kehadiran. Izin: my_attendance.view.
//	@Tags			Presensi Siswa
//	@Produce		json
//	@Security		BearerAuth
//	@Param			month	query		string	false	"YYYY-MM (bawaan: bulan berjalan)"
//	@Success		200		{object}	response.SuccessBody{data=MonthlyResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/attendance/me/monthly [get]
func (h *Handler) Monthly(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	res, err := h.service.Monthly(c.UserContext(), actor, c.Query("month"))
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Records godoc
//
//	@Summary		Data presensi harian
//	@Description	Seluruh siswa berkelas pada tanggal itu (status null = belum presensi). Izin: attendance_records.view.
//	@Tags			Admin Presensi
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			date		query		string	false	"YYYY-MM-DD (bawaan: hari ini)"
//	@Param			class_id	query		string	false	"Filter kelas"
//	@Param			status		query		string	false	"present | late | excused | sick | absent | none"
//	@Param			search		query		string	false	"Cari nama atau NIS"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]DailyItem,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/attendance/records [get]
func (h *Handler) Records(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	class, err := validator.QueryUUID(c, "class_id")
	if err != nil {
		return err
	}
	p := pagination.FromQuery(c)
	items, meta, err := h.service.Records(c.UserContext(), actor, RecordsQuery{SchoolID: school, Date: c.Query("date"),
		ClassID: class, Status: c.Query("status"), Search: c.Query("search"), Page: p.Page, Limit: p.Limit})
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

// Correct godoc
//
//	@Summary		Koreksi atau tambah presensi manual
//	@Description	Hanya hari sekolah sampai hari ini. reason wajib, source = admin, late_minutes wajib bila late. Dicatat di riwayat. Menambah baris baru juga butuh attendance_records.create. Izin: attendance_records.update.
//	@Tags			Admin Presensi
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			studentId	path		string				true	"Student ID (UUID)"
//	@Param			date		path		string				true	"Tanggal (YYYY-MM-DD)"
//	@Param			school_id	query		string				false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		CorrectionRequest	true	"Data koreksi"
//	@Success		200			{object}	response.SuccessBody{data=RecordView}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/attendance/records/{studentId}/{date} [put]
func (h *Handler) Correct(c *fiber.Ctx) error {
	actor, school, student, err := actorSchoolStudent(c)
	if err != nil {
		return err
	}
	var req CorrectionRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Correct(c.UserContext(), actor, school, student, c.Params("date"), req)
	if err != nil {
		return err
	}
	return response.OK(c, "Presensi berhasil disimpan", res)
}

// Delete godoc
//
//	@Summary		Hapus presensi
//	@Description	Hari yang sudah ditutup: baris diganti alpa (sistem). Hari yang belum ditutup, atau sebelum siswa wajib presensi: baris dihapus. reason wajib. Izin: attendance_records.delete.
//	@Tags			Admin Presensi
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			studentId	path		string			true	"Student ID (UUID)"
//	@Param			date		path		string			true	"Tanggal (YYYY-MM-DD)"
//	@Param			school_id	query		string			false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		DeleteRequest	true	"Alasan"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		422			{object}	response.ErrorBody
//	@Router			/attendance/records/{studentId}/{date} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, school, student, err := actorSchoolStudent(c)
	if err != nil {
		return err
	}
	var req DeleteRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, school, student, c.Params("date"), req); err != nil {
		return err
	}
	return response.OK(c, "Presensi berhasil dihapus", nil)
}

// Selfie godoc
//
//	@Summary		URL selfie presensi
//	@Description	URL bertanda tangan berumur pendek (SIGNED_URL_TTL_SECONDS). Guru biasa tidak dapat membuka. Izin: attendance_records.view.
//	@Tags			Admin Presensi
//	@Produce		json
//	@Security		BearerAuth
//	@Param			studentId	path		string	true	"Student ID (UUID)"
//	@Param			date		path		string	true	"Tanggal (YYYY-MM-DD)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=SignedURLResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/attendance/records/{studentId}/{date}/selfie [get]
func (h *Handler) Selfie(c *fiber.Ctx) error {
	actor, school, student, err := actorSchoolStudent(c)
	if err != nil {
		return err
	}
	res, err := h.service.SelfieURL(c.UserContext(), actor, school, student, c.Params("date"))
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Unassigned godoc
//
//	@Summary		Siswa aktif tanpa kelas
//	@Description	Siswa aktif yang belum punya kelas pada semester hari ini: tidak bisa presensi dan tidak dibuatkan alpa. Izin: attendance_records.view.
//	@Tags			Admin Presensi
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=[]UnassignedItem}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/attendance/unassigned-students [get]
func (h *Handler) Unassigned(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	res, err := h.service.Unassigned(c.UserContext(), actor, school)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// SummaryToday godoc
//
//	@Summary		Ringkasan presensi hari ini
//	@Description	Per kelas: hadir, terlambat, izin, sakit, alpa, belum presensi. Kepala Sekolah dan pemegang attendance_records.view melihat semua kelas; guru hanya kelas perwaliannya. Izin: attendance_reports.view.
//	@Tags			Rekap Presensi
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=SummaryResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/attendance/summary/today [get]
func (h *Handler) SummaryToday(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	res, err := h.service.SummaryToday(c.UserContext(), actor, school)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// ClassReport godoc
//
//	@Summary		Rekap bulanan kelas
//	@Description	Per siswa: jumlah hadir, terlambat, izin, sakit, alpa, dan persentase. Kepala Sekolah dan pemegang attendance_records.view: semua kelas; guru hanya kelas perwaliannya (lainnya 403). Izin: attendance_reports.view.
//	@Tags			Rekap Presensi
//	@Produce		json
//	@Security		BearerAuth
//	@Param			class_id	query		string	true	"Class ID (UUID)"
//	@Param			month		query		string	false	"YYYY-MM (bawaan: bulan berjalan)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=ClassReportResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/attendance/reports/class [get]
func (h *Handler) ClassReport(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	class, err := validator.QueryUUID(c, "class_id")
	if err != nil {
		return err
	}
	if class == nil {
		return apperror.Validation([]apperror.FieldError{{Field: "class_id", Message: "wajib diisi"}})
	}
	res, err := h.service.ClassReport(c.UserContext(), actor, school, *class, c.Query("month"))
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// StudentReport godoc
//
//	@Summary		Rekap bulanan satu siswa
//	@Description	Sama dengan rekap siswa sendiri. Kepala Sekolah dan pemegang attendance_records.view: semua siswa; guru hanya siswa di kelas perwaliannya. Tanpa selfie dan lokasi. Izin: attendance_reports.view.
//	@Tags			Rekap Presensi
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Student ID (UUID)"
//	@Param			month		query		string	false	"YYYY-MM (bawaan: bulan berjalan)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=MonthlyResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/attendance/reports/students/{id} [get]
func (h *Handler) StudentReport(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.service.StudentReport(c.UserContext(), actor, school, id, c.Query("month"))
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// GetSettings godoc
//
//	@Summary		Pengaturan presensi
//	@Description	Jam (HH:MM menurut zona waktu sekolah), hari kerja, selfie, geofence, dan aturan izin. Izin: attendance_settings.view.
//	@Tags			Admin Presensi
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=SettingsResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/attendance/settings [get]
func (h *Handler) GetSettings(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	res, err := h.service.GetSettings(c.UserContext(), actor, school)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// UpdateSettings godoc
//
//	@Summary		Ubah pengaturan presensi
//	@Description	opens_at < on_time_until <= closes_at; work_days 1 (Senin) sampai 7 tanpa duplikat; geofence (flag/enforce) membutuhkan latitude, longitude, dan radius. Zona waktu diubah lewat profil sekolah. Izin: attendance_settings.update.
//	@Tags			Admin Presensi
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		SettingsRequest	true	"Pengaturan"
//	@Success		200		{object}	response.SuccessBody{data=SettingsResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/attendance/settings [put]
func (h *Handler) UpdateSettings(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req SettingsRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdateSettings(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Pengaturan presensi berhasil disimpan", res)
}

func actorAndSchool(c *fiber.Ctx) (identity.Identity, *uuid.UUID, error) {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return actor, nil, err
	}
	school, err := validator.QueryUUID(c, "school_id")
	return actor, school, err
}

func actorSchoolStudent(c *fiber.Ctx) (identity.Identity, *uuid.UUID, uuid.UUID, error) {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return actor, nil, uuid.Nil, err
	}
	id, err := validator.ParamUUID(c, "studentId")
	return actor, school, id, err
}
