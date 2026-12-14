package academic

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul academic.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// ListYears godoc
//
//	@Summary		Daftar tahun pelajaran
//	@Description	Tahun pelajaran sekolah beserta kedua semesternya, terbaru lebih dulu. Pengguna platform wajib mengisi school_id. Izin: academic_years.view.
//	@Tags			Akademik
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]YearResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/academic-years [get]
func (h *Handler) ListYears(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	p := pagination.FromQuery(c)
	items, meta, err := h.service.ListYears(c.UserContext(), actor, ListQuery{Page: p.Page, Limit: p.Limit, SchoolID: school})
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

// GetYear godoc
//
//	@Summary	Detail tahun pelajaran
//	@Tags		Akademik
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id			path		string	true	"Academic year ID (UUID)"
//	@Param		school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success	200			{object}	response.SuccessBody{data=YearResponse}
//	@Failure	400			{object}	response.ErrorBody
//	@Failure	401			{object}	response.ErrorBody
//	@Failure	403			{object}	response.ErrorBody
//	@Failure	404			{object}	response.ErrorBody
//	@Router		/academic-years/{id} [get]
func (h *Handler) GetYear(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.GetYear(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// CreateYear godoc
//
//	@Summary		Tambah tahun pelajaran
//	@Description	Membuat tahun pelajaran beserta dua semester (Ganjil dan Genap) dalam satu transaksi. Nama YYYY/YYYY+1; semester di dalam rentang tahun dan tidak beririsan. Izin: academic_years.create.
//	@Tags			Akademik
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		CreateYearRequest	true	"Tahun pelajaran dan dua semester"
//	@Success		201		{object}	response.SuccessBody{data=YearResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/academic-years [post]
func (h *Handler) CreateYear(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req CreateYearRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.CreateYear(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Tahun pelajaran berhasil dibuat", res)
}

// UpdateYear godoc
//
//	@Summary		Ubah tahun pelajaran
//	@Description	Mengubah nama dan rentang tanggal; rentang baru harus memuat kedua semesternya. Izin: academic_years.update.
//	@Tags			Akademik
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string				true	"Academic year ID (UUID)"
//	@Param			school_id	query		string				false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		UpdateYearRequest	true	"Data tahun pelajaran"
//	@Success		200			{object}	response.SuccessBody{data=YearResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/academic-years/{id} [put]
func (h *Handler) UpdateYear(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req UpdateYearRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdateYear(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Tahun pelajaran berhasil diperbarui", res)
}

// DeleteYear godoc
//
//	@Summary		Hapus tahun pelajaran
//	@Description	Menghapus tahun pelajaran beserta semesternya. Ditolak bila semesternya aktif atau sudah dipakai kelas. Izin: academic_years.delete.
//	@Tags			Akademik
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Academic year ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/academic-years/{id} [delete]
func (h *Handler) DeleteYear(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.DeleteYear(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Tahun pelajaran berhasil dihapus", nil)
}

// ListSemesters godoc
//
//	@Summary		Daftar semester
//	@Description	Semester milik sekolah, terbaru lebih dulu; bisa difilter academic_year_id. Dapat diakses semua pengguna sekolah yang login.
//	@Tags			Akademik
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id			query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			academic_year_id	query		string	false	"Filter tahun pelajaran"
//	@Success		200					{object}	response.SuccessBody{data=[]SemesterResponse}
//	@Failure		400					{object}	response.ErrorBody
//	@Failure		401					{object}	response.ErrorBody
//	@Router			/semesters [get]
func (h *Handler) ListSemesters(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	yearID, err := validator.QueryUUID(c, "academic_year_id")
	if err != nil {
		return err
	}
	items, err := h.service.ListSemesters(c.UserContext(), actor, school, yearID)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", items)
}

// ActiveSemester godoc
//
//	@Summary		Semester aktif
//	@Description	Semester aktif milik sekolah beserta nama tahun pelajarannya. 404 bila belum ada. Dapat diakses semua pengguna sekolah yang login.
//	@Tags			Akademik
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=ActiveSemesterResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/semesters/active [get]
func (h *Handler) ActiveSemester(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	res, err := h.service.GetActiveSemester(c.UserContext(), actor, school)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// UpdateSemester godoc
//
//	@Summary		Ubah tanggal semester
//	@Description	Tanggal harus di dalam rentang tahun pelajaran dan tidak beririsan dengan semester lain. Izin: academic_years.update.
//	@Tags			Akademik
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string					true	"Semester ID (UUID)"
//	@Param			school_id	query		string					false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		UpdateSemesterRequest	true	"Tanggal semester"
//	@Success		200			{object}	response.SuccessBody{data=SemesterResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/semesters/{id} [put]
func (h *Handler) UpdateSemester(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req UpdateSemesterRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdateSemester(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Semester berhasil diperbarui", res)
}

// ActivateSemester godoc
//
//	@Summary		Aktifkan semester
//	@Description	Menjadikan semester aktif; semester aktif sebelumnya dinonaktifkan dalam transaksi yang sama. Izin: academic_years.update.
//	@Tags			Akademik
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Semester ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=SemesterResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/semesters/{id}/activate [post]
func (h *Handler) ActivateSemester(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.ActivateSemester(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "Semester berhasil diaktifkan", res)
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
