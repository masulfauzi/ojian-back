package student

import (
	"path/filepath"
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

// maxImportFileSize membatasi ukuran file impor (body Fiber dibatasi 10 MB).
const maxImportFileSize = 5 * 1024 * 1024

// Handler adalah lapisan HTTP modul student.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// List godoc
//
//	@Summary		Daftar siswa
//	@Description	Siswa sekolah beserta kelasnya pada semester (default: semester aktif). Filter class_id menampilkan anggota kelas; unassigned=true menampilkan siswa aktif yang belum punya kelas. Izin: students.view.
//	@Tags			Siswa
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Param			search		query		string	false	"Cari nama, NIS, atau NISN"
//	@Param			status		query		string	false	"Filter status"	Enums(active, graduated, transferred, dropped_out)
//	@Param			semester_id	query		string	false	"Semester untuk kolom kelas dan filter (default: semester aktif)"
//	@Param			class_id	query		string	false	"Hanya anggota kelas ini pada semester tersebut"
//	@Param			unassigned	query		bool	false	"Hanya siswa aktif yang belum punya kelas pada semester tersebut"
//	@Success		200			{object}	response.SuccessBody{data=[]StudentResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/students [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	q := ListQuery{SchoolID: school, Search: c.Query("search"), Status: c.Query("status")}
	if q.SemesterID, err = validator.QueryUUID(c, "semester_id"); err != nil {
		return err
	}
	if q.ClassID, err = validator.QueryUUID(c, "class_id"); err != nil {
		return err
	}
	if raw := c.Query("unassigned"); raw != "" {
		if q.Unassigned, err = strconv.ParseBool(raw); err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "unassigned", Message: "harus true atau false"}})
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
//	@Summary		Detail siswa
//	@Description	Data siswa, akun, dan kelas pada semester aktif. Izin: students.view.
//	@Tags			Siswa
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Student ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=StudentResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/students/{id} [get]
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
//	@Summary		Tambah siswa
//	@Description	Membuat akun siswa (username = NISN, wajib ganti password saat login pertama) dan data kesiswaan dalam satu transaksi. Password kosong → dibuat acak dan dikembalikan sekali di initial_password. class_id opsional menempatkan siswa pada semester aktif. Izin: students.create.
//	@Tags			Siswa
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		CreateStudentRequest	true	"Data siswa"
//	@Success		201		{object}	response.SuccessBody{data=CreateStudentResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/students [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req CreateStudentRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Siswa berhasil dibuat", res)
}

// Update godoc
//
//	@Summary		Ubah siswa
//	@Description	Mengubah data siswa dan akunnya (nama, NISN = username, email). Status selain active menonaktifkan akun; kembali active mengaktifkannya. Izin: students.update.
//	@Tags			Siswa
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string					true	"Student ID (UUID)"
//	@Param			school_id	query		string					false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		UpdateStudentRequest	true	"Data siswa"
//	@Success		200			{object}	response.SuccessBody{data=StudentResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/students/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req UpdateStudentRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Siswa berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus siswa
//	@Description	Soft delete siswa beserta akunnya. Riwayat kelas tetap tersimpan; NIS/NISN dapat dipakai lagi. Izin: students.delete.
//	@Tags			Siswa
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Student ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/students/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Siswa berhasil dihapus", nil)
}

// ClassHistory godoc
//
//	@Summary		Riwayat kelas siswa
//	@Description	Kelas siswa di setiap semester, urut dari yang terlama. Izin: students.view.
//	@Tags			Siswa
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Student ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=[]ClassHistoryItem}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/students/{id}/class-history [get]
func (h *Handler) ClassHistory(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	items, err := h.service.ClassHistory(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", items)
}

// Import godoc
//
//	@Summary		Impor siswa dari Excel
//	@Description	Unggah file .xlsx (maks 5 MB, 2000 baris) sesuai template. Setiap baris diproses seperti tambah siswa dalam transaksinya sendiri; laporan berisi baris yang berhasil (dengan password awal bila dibuat otomatis) dan yang gagal beserta alasannya. Kolom kelas memakai nama kelas pada tahun pelajaran semester aktif. Izin: students.create.
//	@Tags			Siswa
//	@Accept			multipart/form-data
//	@Produce		json
//	@Security		BearerAuth
//	@Param			file		formData	file	true	"File Excel .xlsx"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=ImportReport}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/students/import [post]
func (h *Handler) Import(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	fh, err := c.FormFile("file")
	if err != nil {
		return apperror.BadRequest("File wajib diunggah pada field 'file'")
	}
	if strings.ToLower(filepath.Ext(fh.Filename)) != ".xlsx" {
		return apperror.BadRequest("File harus berformat .xlsx")
	}
	if fh.Size > maxImportFileSize {
		return apperror.BadRequest("Ukuran file maksimal 5 MB")
	}
	f, err := fh.Open()
	if err != nil {
		return apperror.BadRequest("File tidak dapat dibaca")
	}
	defer f.Close()

	report, err := h.service.Import(c.UserContext(), actor, school, f)
	if err != nil {
		return err
	}
	return response.OK(c, "Impor selesai", report)
}

// ImportTemplate godoc
//
//	@Summary		Unduh template impor siswa
//	@Description	File .xlsx berisi header kolom (nisn, nis, nama, jenis_kelamin, tempat_lahir, tanggal_lahir, tanggal_masuk, kelas, email, password) dan satu baris contoh. Izin: students.create.
//	@Tags			Siswa
//	@Produce		application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
//	@Security		BearerAuth
//	@Success		200	{file}		binary
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Router			/students/import/template [get]
func (h *Handler) ImportTemplate(c *fiber.Ctx) error {
	b, err := h.service.Template()
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set(fiber.HeaderContentDisposition, `attachment; filename="template-impor-siswa.xlsx"`)
	return c.Send(b)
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
