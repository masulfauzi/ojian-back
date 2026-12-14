package journal

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// xlsxType adalah Content-Type berkas Excel.
const xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// Handler adalah lapisan HTTP modul journal.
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

// page: bawaan 50, maksimal 200 (issue-jurnal.md).
func page(c *fiber.Ctx) (int, int) {
	p, _ := strconv.Atoi(c.Query("page"))
	l, _ := strconv.Atoi(c.Query("limit"))
	if p < 1 {
		p = 1
	}
	if l < 1 {
		l = 50
	}
	if l > 200 {
		l = 200
	}
	return p, l
}

func (h *Handler) listQuery(c *fiber.Ctx) (ListQuery, error) {
	q := ListQuery{Month: c.Query("month"), From: c.Query("from"), To: c.Query("to"), Search: c.Query("search"),
		IncludeAttendance: strings.Contains(c.Query("include"), "attendance_summary")}
	q.SemesterID, q.Header = semester(c)
	q.Page, q.Limit = page(c)
	var err error
	for name, dst := range map[string]**uuid.UUID{"school_id": &q.SchoolID, "class_id": &q.ClassID,
		"subject_id": &q.SubjectID, "teacher_id": &q.TeacherID} {
		if *dst, err = validator.QueryUUID(c, name); err != nil {
			return q, err
		}
	}
	return q, nil
}

// Mine godoc
//
//	@Summary		Jurnal mengajar saya
//	@Description	Jurnal milik guru yang login pada semester kerja (semester_id atau header X-Semester-ID; kosong = semester aktif). Filter month (YYYY-MM) atau from/to, class_id, subject_id, search (materi), include=attendance_summary. Paginasi bawaan 50, maks 200. Izin: my_journals.view.
//	@Tags			Jurnal Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			month			query		string	false	"YYYY-MM"
//	@Param			from			query		string	false	"YYYY-MM-DD (di dalam semester)"
//	@Param			to				query		string	false	"YYYY-MM-DD (di dalam semester)"
//	@Param			class_id		query		string	false	"Filter kelas"
//	@Param			subject_id		query		string	false	"Filter mapel"
//	@Param			search			query		string	false	"Cari materi"
//	@Param			include			query		string	false	"attendance_summary"
//	@Param			page			query		int		false	"Nomor halaman"				default(1)
//	@Param			limit			query		int		false	"Jumlah per halaman (maks 200)"	default(50)
//	@Success		200				{object}	response.SuccessBody{data=ListResponse,meta=pagination.Meta}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody	"SEMESTER_NOT_FOUND"
//	@Failure		409				{object}	response.ErrorBody	"NO_ACTIVE_SEMESTER"
//	@Router			/journals/me [get]
func (h *Handler) Mine(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q, err := h.listQuery(c)
	if err != nil {
		return err
	}
	res, total, err := h.service.Mine(c.UserContext(), actor, q)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", res, pagination.NewMeta(pagination.Params{Page: q.Page, Limit: q.Limit}, total))
}

// List godoc
//
//	@Summary		Rekap jurnal semua guru
//	@Description	Jurnal semua guru di sekolah pada semester kerja. Filter teacher_id, class_id, subject_id, month atau from/to, search. Izin: journal_reports.view.
//	@Tags			Rekap Jurnal
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			teacher_id		query		string	false	"Filter guru"
//	@Param			class_id		query		string	false	"Filter kelas"
//	@Param			subject_id		query		string	false	"Filter mapel"
//	@Param			month			query		string	false	"YYYY-MM"
//	@Param			from			query		string	false	"YYYY-MM-DD"
//	@Param			to				query		string	false	"YYYY-MM-DD"
//	@Param			search			query		string	false	"Cari materi"
//	@Param			include			query		string	false	"attendance_summary"
//	@Param			page			query		int		false	"Nomor halaman"				default(1)
//	@Param			limit			query		int		false	"Jumlah per halaman (maks 200)"	default(50)
//	@Success		200				{object}	response.SuccessBody{data=ListResponse,meta=pagination.Meta}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Router			/journals [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q, err := h.listQuery(c)
	if err != nil {
		return err
	}
	res, total, err := h.service.List(c.UserContext(), actor, q)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", res, pagination.NewMeta(pagination.Params{Page: q.Page, Limit: q.Limit}, total))
}

// Create godoc
//
//	@Summary		Tambah jurnal
//	@Description	Jurnal milik guru yang login (teacher_id tidak diterima dari body). Tanggal tidak setelah hari ini, paling lama edit_window_days ke belakang, di dalam semester kerja, dan hari sekolah. Kode error: JOURNAL_DATE_FUTURE, JOURNAL_DATE_TOO_OLD, JOURNAL_DATE_OUTSIDE_SEMESTER, NOT_SCHOOL_DAY, JOURNAL_PERIOD_INVALID, CLASS_NOT_IN_SEMESTER (422); JOURNAL_PERIOD_OVERLAP (409). Bila Administrasi aktif dan kelas-mapel di luar tugas mengajar guru, jurnal tetap disimpan dengan outside_assignment=true dan warning. Izin: my_journals.create.
//	@Tags			Jurnal Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string			false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string			false	"Alternatif semester_id"
//	@Param			body			body		JournalRequest	true	"Data jurnal"
//	@Success		201				{object}	response.SuccessBody{data=JournalResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/journals [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req JournalRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	sq, sh := semester(c)
	res, err := h.service.Create(c.UserContext(), actor, sq, sh, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Jurnal berhasil disimpan", res)
}

// Options godoc
//
//	@Summary		Pilihan kelas & mapel jurnal
//	@Description	Bila produk Administrasi aktif dan guru punya tugas mengajar pada semester kerja: source=assignments dengan kelas-mapel dari pembagian tugas. Selain itu source=free (pakai daftar kelas dan mapel biasa). Jurnal di luar tugas mengajar tetap boleh, hanya diberi outside_assignment dan warning. Izin: my_journals.view.
//	@Tags			Jurnal Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=OptionsResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody	"SEMESTER_NOT_FOUND"
//	@Failure		409				{object}	response.ErrorBody	"NO_ACTIVE_SEMESTER"
//	@Router			/journals/options [get]
func (h *Handler) Options(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	sq, sh := semester(c)
	res, err := h.service.Options(c.UserContext(), actor, sq, sh)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Get godoc
//
//	@Summary		Detail jurnal
//	@Description	Hanya jurnal milik sendiri (lainnya 404), beserta ringkasan kehadiran kelas. Izin: my_journals.view.
//	@Tags			Jurnal Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Journal ID (UUID)"
//	@Success		200	{object}	response.SuccessBody{data=JournalResponse}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/journals/{id} [get]
func (h *Handler) Get(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.service.Get(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Update godoc
//
//	@Summary		Ubah jurnal
//	@Description	Hanya milik sendiri dan selama masih dalam jendela edit (JOURNAL_LOCKED 409). Perubahan divalidasi ulang seperti saat membuat. Izin: my_journals.update.
//	@Tags			Jurnal Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id				path		string			true	"Journal ID (UUID)"
//	@Param			semester_id		query		string			false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string			false	"Alternatif semester_id"
//	@Param			body			body		JournalRequest	true	"Data jurnal"
//	@Success		200				{object}	response.SuccessBody{data=JournalResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/journals/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req JournalRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	sq, sh := semester(c)
	res, err := h.service.Update(c.UserContext(), actor, sq, sh, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Jurnal berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus jurnal
//	@Description	Hanya milik sendiri dan selama masih dalam jendela edit (JOURNAL_LOCKED 409). Izin: my_journals.delete.
//	@Tags			Jurnal Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Journal ID (UUID)"
//	@Success		200	{object}	response.SuccessBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Failure		409	{object}	response.ErrorBody
//	@Router			/journals/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, id); err != nil {
		return err
	}
	return response.OK(c, "Jurnal berhasil dihapus", nil)
}

// Students godoc
//
//	@Summary		Siswa dan kehadiran pada jurnal
//	@Description	Siswa aktif kelas pada semester jurnal dengan status presensi PAGI pada tanggal jurnal (bukan kehadiran per jam pelajaran). Hari lampau tanpa presensi = absent, hari ini tanpa presensi = null. Tanpa selfie dan lokasi. Pemilik jurnal (my_journals.view) atau admin (journal_reports.view); lainnya 404.
//	@Tags			Jurnal Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Journal ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=StudentsResponse}
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/journals/{id}/students [get]
func (h *Handler) Students(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	school, err := validator.QueryUUID(c, "school_id")
	if err != nil {
		return err
	}
	res, err := h.service.Students(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Summary godoc
//
//	@Summary		Ringkasan jurnal saya
//	@Description	Jumlah pertemuan, total jam pelajaran, per bulan, dan per kelas+mapel pada semester kerja. Izin: my_journals.view.
//	@Tags			Jurnal Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=SummaryResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Failure		409				{object}	response.ErrorBody
//	@Router			/journals/me/summary [get]
func (h *Handler) Summary(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	sq, sh := semester(c)
	res, err := h.service.Summary(c.UserContext(), actor, sq, sh)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

func (h *Handler) exportQuery(c *fiber.Ctx) (ExportQuery, error) {
	q := ExportQuery{From: c.Query("from"), To: c.Query("to"), IncludeAttendance: c.Query("include_attendance") != "false"}
	q.SemesterID, q.Header = semester(c)
	var err error
	if q.SchoolID, err = validator.QueryUUID(c, "school_id"); err != nil {
		return q, err
	}
	q.TeacherID, err = validator.QueryUUID(c, "teacher_id")
	return q, err
}

func sendFile(c *fiber.Ctx, f *ExportFile) error {
	c.Set(fiber.HeaderContentType, xlsxType)
	c.Set(fiber.HeaderContentDisposition, `attachment; filename="`+f.Filename+`"; filename*=UTF-8''`+url.PathEscape(f.Filename))
	return c.Status(fiber.StatusOK).Send(f.Data)
}

// ExportMine godoc
//
//	@Summary		Unduh jurnal saya (Excel)
//	@Description	Berkas .xlsx: sheet "Jurnal Mengajar" (judul, identitas, tabel, total JP, tanda tangan) dan "Rekap" per kelas+mapel. include_attendance=false menghilangkan kolom kehadiran. Lebih dari EXPORT_MAX_ROWS baris: EXPORT_TOO_LARGE (422); terlalu sering: RATE_LIMITED (429). Izin: my_journals.view.
//	@Tags			Jurnal Mengajar
//	@Produce		application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
//	@Security		BearerAuth
//	@Param			semester_id			query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID		header		string	false	"Alternatif semester_id"
//	@Param			from				query		string	false	"YYYY-MM-DD (di dalam semester)"
//	@Param			to					query		string	false	"YYYY-MM-DD (di dalam semester)"
//	@Param			include_attendance	query		bool	false	"Sertakan kolom kehadiran"	default(true)
//	@Success		200					{file}		binary
//	@Failure		401					{object}	response.ErrorBody
//	@Failure		403					{object}	response.ErrorBody
//	@Failure		404					{object}	response.ErrorBody
//	@Failure		409					{object}	response.ErrorBody
//	@Failure		422					{object}	response.ErrorBody
//	@Failure		429					{object}	response.ErrorBody
//	@Router			/journals/me/export [get]
func (h *Handler) ExportMine(c *fiber.Ctx) error {
	return h.export(c, true)
}

// Export godoc
//
//	@Summary		Unduh rekap jurnal (Excel, admin)
//	@Description	Dengan teacher_id: format sama dengan ekspor guru. Tanpa teacher_id: sheet "Jurnal" (kolom Guru, urut guru lalu tanggal) dan "Rekap Guru". EXPORT_TOO_LARGE (422), RATE_LIMITED (429). Izin: journal_reports.view.
//	@Tags			Rekap Jurnal
//	@Produce		application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
//	@Security		BearerAuth
//	@Param			school_id			query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id			query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID		header		string	false	"Alternatif semester_id"
//	@Param			teacher_id			query		string	false	"Satu guru (kosong = semua guru)"
//	@Param			from				query		string	false	"YYYY-MM-DD (di dalam semester)"
//	@Param			to					query		string	false	"YYYY-MM-DD (di dalam semester)"
//	@Param			include_attendance	query		bool	false	"Sertakan kolom kehadiran"	default(true)
//	@Success		200					{file}		binary
//	@Failure		400					{object}	response.ErrorBody
//	@Failure		401					{object}	response.ErrorBody
//	@Failure		403					{object}	response.ErrorBody
//	@Failure		404					{object}	response.ErrorBody
//	@Failure		409					{object}	response.ErrorBody
//	@Failure		422					{object}	response.ErrorBody
//	@Failure		429					{object}	response.ErrorBody
//	@Router			/journals/export [get]
func (h *Handler) Export(c *fiber.Ctx) error {
	return h.export(c, false)
}

func (h *Handler) export(c *fiber.Ctx, mine bool) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q, err := h.exportQuery(c)
	if err != nil {
		return err
	}
	f, err := h.service.Export(c.UserContext(), actor, q, mine)
	if err != nil {
		return err
	}
	return sendFile(c, f)
}

// GetSettings godoc
//
//	@Summary		Pengaturan jurnal
//	@Description	Nilai bawaan dipakai bila sekolah belum menyimpan pengaturan. Izin: journal_settings.view.
//	@Tags			Rekap Jurnal
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=SettingsResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/journal-settings [get]
func (h *Handler) GetSettings(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	school, err := validator.QueryUUID(c, "school_id")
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
//	@Summary		Ubah pengaturan jurnal
//	@Description	max_period, edit_window_days, schedule_min_occurrences, serta data tanda tangan laporan (kepala sekolah, NIP, kota). Izin: journal_settings.update.
//	@Tags			Rekap Jurnal
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		SettingsRequest	true	"Pengaturan"
//	@Success		200		{object}	response.SuccessBody{data=SettingsResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/journal-settings [put]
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
	return response.OK(c, "Pengaturan jurnal berhasil disimpan", res)
}
