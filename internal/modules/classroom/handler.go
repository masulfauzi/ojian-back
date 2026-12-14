package classroom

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

// Handler adalah lapisan HTTP modul classroom.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// List godoc
//
//	@Summary		Daftar kelas
//	@Description	Kelas sekolah (urut tingkat lalu nama) beserta wali kelas dan jumlah siswa pada semester (default: semester aktif). Izin: classes.view.
//	@Tags			Kelas
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id			query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			academic_year_id	query		string	false	"Filter tahun pelajaran"
//	@Param			grade_level			query		int		false	"Filter tingkat"
//	@Param			search				query		string	false	"Cari nama kelas"
//	@Param			semester_id			query		string	false	"Semester untuk jumlah siswa (default: semester aktif)"
//	@Param			page				query		int		false	"Nomor halaman"					default(1)
//	@Param			limit				query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200					{object}	response.SuccessBody{data=[]ClassResponse,meta=pagination.Meta}
//	@Failure		400					{object}	response.ErrorBody
//	@Failure		401					{object}	response.ErrorBody
//	@Failure		403					{object}	response.ErrorBody
//	@Router			/classes [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, school, err := actorAndSchool(c)
	if err != nil {
		return err
	}
	q := ListQuery{SchoolID: school, Search: c.Query("search")}
	if q.AcademicYearID, err = validator.QueryUUID(c, "academic_year_id"); err != nil {
		return err
	}
	if q.SemesterID, err = validator.QueryUUID(c, "semester_id"); err != nil {
		return err
	}
	if raw := c.Query("grade_level"); raw != "" {
		g, err := strconv.Atoi(raw)
		if err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "grade_level", Message: "harus berupa angka"}})
		}
		q.GradeLevel = int16(g)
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
//	@Summary	Detail kelas
//	@Tags		Kelas
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id			path		string	true	"Class ID (UUID)"
//	@Param		school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success	200			{object}	response.SuccessBody{data=ClassResponse}
//	@Failure	400			{object}	response.ErrorBody
//	@Failure	401			{object}	response.ErrorBody
//	@Failure	403			{object}	response.ErrorBody
//	@Failure	404			{object}	response.ErrorBody
//	@Router		/classes/{id} [get]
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
//	@Summary		Tambah kelas
//	@Description	Kelas dibuat per tahun pelajaran. Tingkat divalidasi terhadap jenjang sekolah (SD/MI 1-6, SMP/MTs 7-9, SMA/MA 10-12, SMK 10-13); wali kelas harus guru di sekolah yang sama. Izin: classes.create.
//	@Tags			Kelas
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		CreateClassRequest	true	"Data kelas"
//	@Success		201		{object}	response.SuccessBody{data=ClassResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/classes [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req CreateClassRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Kelas berhasil dibuat", res)
}

// Update godoc
//
//	@Summary		Ubah kelas
//	@Description	Mengubah nama, tingkat, dan wali kelas (homeroom_user_id kosong = tanpa wali kelas). Izin: classes.update.
//	@Tags			Kelas
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string				true	"Class ID (UUID)"
//	@Param			school_id	query		string				false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		UpdateClassRequest	true	"Data kelas"
//	@Success		200			{object}	response.SuccessBody{data=ClassResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/classes/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req UpdateClassRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Kelas berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus kelas
//	@Description	Ditolak (409) bila kelas sudah memiliki riwayat anggota. Izin: classes.delete.
//	@Tags			Kelas
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Class ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/classes/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Kelas berhasil dihapus", nil)
}

// Copy godoc
//
//	@Summary		Salin kelas dari tahun pelajaran lain
//	@Description	Menyalin nama dan tingkat kelas (tanpa wali kelas). Aman diulang: kelas dengan nama sama dilewati. Izin: classes.create.
//	@Tags			Kelas
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		CopyClassesRequest	true	"Tahun asal dan tujuan"
//	@Success		200		{object}	response.SuccessBody{data=CountResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/classes/copy [post]
func (h *Handler) Copy(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req CopyClassesRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Copy(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Kelas berhasil disalin", res)
}

// Members godoc
//
//	@Summary		Anggota kelas
//	@Description	Siswa dalam kelas pada semester (default: semester aktif), urut nama. Izin: classes.view.
//	@Tags			Kelas
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Class ID (UUID)"
//	@Param			semester_id	query		string	false	"Semester (default: semester aktif)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=[]MemberResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/classes/{id}/students [get]
func (h *Handler) Members(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	semesterID, err := validator.QueryUUID(c, "semester_id")
	if err != nil {
		return err
	}
	items, err := h.service.Members(c.UserContext(), actor, school, id, semesterID)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", items)
}

// SetMembers godoc
//
//	@Summary		Tempatkan/pindahkan siswa ke kelas
//	@Description	Menempatkan siswa aktif ke kelas pada semester. Siswa yang sudah punya kelas di semester itu dipindahkan. Semester harus pada tahun pelajaran kelas. Izin: classes.update.
//	@Tags			Kelas
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string				true	"Class ID (UUID)"
//	@Param			school_id	query		string				false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		SetMembersRequest	true	"Semester dan daftar siswa"
//	@Success		200			{object}	response.SuccessBody{data=[]MemberResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/classes/{id}/students [put]
func (h *Handler) SetMembers(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req SetMembersRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	items, err := h.service.SetMembers(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Anggota kelas berhasil diperbarui", items)
}

// RemoveMember godoc
//
//	@Summary		Keluarkan siswa dari kelas
//	@Description	Menghapus keanggotaan siswa pada semester (default: semester aktif). Izin: classes.update.
//	@Tags			Kelas
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Class ID (UUID)"
//	@Param			studentId	path		string	true	"Student ID (UUID)"
//	@Param			semester_id	query		string	false	"Semester (default: semester aktif)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/classes/{id}/students/{studentId} [delete]
func (h *Handler) RemoveMember(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	studentID, err := validator.ParamUUID(c, "studentId")
	if err != nil {
		return err
	}
	semesterID, err := validator.QueryUUID(c, "semester_id")
	if err != nil {
		return err
	}
	if err := h.service.RemoveMember(c.UserContext(), actor, school, id, studentID, semesterID); err != nil {
		return err
	}
	return response.OK(c, "Siswa dikeluarkan dari kelas", nil)
}

// CopyMemberships godoc
//
//	@Summary		Salin keanggotaan kelas ke semester ini
//	@Description	Menyalin keanggotaan siswa aktif dari semester asal ke semester {id} pada tahun pelajaran yang sama (Ganjil → Genap). Siswa yang sudah punya kelas di tujuan dilewati. Izin: classes.update.
//	@Tags			Kelas
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string					true	"Semester tujuan (UUID)"
//	@Param			school_id	query		string					false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		CopyMembershipsRequest	true	"Semester asal"
//	@Success		200			{object}	response.SuccessBody{data=CountResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/semesters/{id}/copy-memberships [post]
func (h *Handler) CopyMemberships(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolAndID(c)
	if err != nil {
		return err
	}
	var req CopyMembershipsRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.CopyMemberships(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Keanggotaan kelas berhasil disalin", res)
}

// Promote godoc
//
//	@Summary		Proses naik kelas dan kelulusan
//	@Description	Dalam satu transaksi: anggota kelas asal (semester asal) dimasukkan ke kelas tujuan (semester tujuan) sesuai pemetaan; kelas yang dipetakan tanpa to_class_id berarti siswanya lulus (status graduated, akun dinonaktifkan). student_ids membatasi siswa yang mengikuti pemetaan; overrides mengarahkan siswa tertentu ke kelas lain (mis. tidak naik). activate=true mengaktifkan semester tujuan. Izin: classes.update.
//	@Tags			Kelas
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		PromotionRequest	true	"Data kenaikan kelas"
//	@Success		200		{object}	response.SuccessBody{data=PromotionResult}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Router			/promotions [post]
func (h *Handler) Promote(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req PromotionRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Promote(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Kenaikan kelas berhasil diproses", res)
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
