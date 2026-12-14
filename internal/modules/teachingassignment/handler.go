package teachingassignment

import (
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// maxImportFileSize membatasi ukuran file impor (body Fiber dibatasi 10 MB).
const maxImportFileSize = 5 * 1024 * 1024

// Handler adalah lapisan HTTP modul teachingassignment.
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

func actorSchoolID(c *fiber.Ctx) (identity.Identity, *uuid.UUID, uuid.UUID, error) {
	actor, school, err := actorSchool(c)
	if err != nil {
		return actor, nil, uuid.Nil, err
	}
	id, err := validator.ParamUUID(c, "id")
	return actor, school, id, err
}

func sendFile(c *fiber.Ctx, f *File) error {
	c.Set(fiber.HeaderContentType, f.ContentType)
	c.Set(fiber.HeaderContentDisposition, `attachment; filename="`+f.Filename+`"; filename*=UTF-8''`+url.PathEscape(f.Filename))
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Status(fiber.StatusOK).Send(f.Data)
}

func queryGrade(c *fiber.Ctx) (int16, error) {
	raw := c.Query("grade_level")
	if raw == "" {
		return 0, nil
	}
	g, err := strconv.Atoi(raw)
	if err != nil || g < 1 || g > 13 {
		return 0, apperror.Validation([]apperror.FieldError{{Field: "grade_level", Message: "harus 1 sampai 13"}})
	}
	return int16(g), nil
}

// ---- struktur kurikulum ----

// ListAllocations godoc
//
//	@Summary		Struktur kurikulum
//	@Description	Alokasi JP per minggu per mapel per tingkat pada satu tahun pelajaran (academic_year_id; kosong = tahun pelajaran semester kerja). Filter grade_level. Izin: curriculum_structure.view.
//	@Tags			Struktur Kurikulum
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id			query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			academic_year_id	query		string	false	"Tahun pelajaran (bawaan: tahun pelajaran semester kerja)"
//	@Param			semester_id			query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID		header		string	false	"Alternatif semester_id"
//	@Param			grade_level			query		int		false	"Tingkat 1-13"
//	@Success		200					{object}	response.SuccessBody{data=AllocationListResponse}
//	@Failure		400					{object}	response.ErrorBody
//	@Failure		401					{object}	response.ErrorBody
//	@Failure		403					{object}	response.ErrorBody
//	@Failure		404					{object}	response.ErrorBody
//	@Router			/curriculum-allocations [get]
func (h *Handler) ListAllocations(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	year, err := validator.QueryUUID(c, "academic_year_id")
	if err != nil {
		return err
	}
	grade, err := queryGrade(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.ListAllocations(c.UserContext(), actor, school, year, grade, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// CreateAllocation godoc
//
//	@Summary		Tambah alokasi kurikulum
//	@Description	Alokasi JP per minggu satu mapel pada satu tingkat. Satu alokasi per (tahun pelajaran, tingkat, mapel): duplikat 409. Mapel nonaktif 422 SUBJECT_NOT_USABLE. Izin: curriculum_structure.create.
//	@Tags			Struktur Kurikulum
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string				false	"Semester kerja (dipakai bila academic_year_id kosong)"
//	@Param			X-Semester-ID	header		string				false	"Alternatif semester_id"
//	@Param			body			body		AllocationRequest	true	"Alokasi"
//	@Success		201				{object}	response.SuccessBody{data=AllocationResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/curriculum-allocations [post]
func (h *Handler) CreateAllocation(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req AllocationRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.CreateAllocation(c.UserContext(), actor, req, q, hd)
	if err != nil {
		return err
	}
	return response.Created(c, "Alokasi kurikulum ditambahkan", res)
}

// BulkAllocations godoc
//
//	@Summary		Simpan banyak alokasi kurikulum
//	@Description	Upsert per (tingkat, mapel) dalam satu transaksi. replace_grades: tingkat yang alokasinya diganti total (alokasi lain pada tingkat itu yang tidak ada di items dihapus). Error per butir di field items[i]. Izin: curriculum_structure.create.
//	@Tags			Struktur Kurikulum
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string					false	"Semester kerja (dipakai bila academic_year_id kosong)"
//	@Param			X-Semester-ID	header		string					false	"Alternatif semester_id"
//	@Param			body			body		BulkAllocationRequest	true	"Daftar alokasi"
//	@Success		200				{object}	response.SuccessBody{data=BulkAllocationResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Router			/curriculum-allocations/bulk [post]
func (h *Handler) BulkAllocations(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req BulkAllocationRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.BulkAllocations(c.UserContext(), actor, req, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "Struktur kurikulum disimpan", res)
}

// UpdateAllocation godoc
//
//	@Summary		Ubah alokasi kurikulum
//	@Description	Mengubah JP per minggu. Menurunkan alokasi di bawah JP yang sudah dibagi tetap boleh; laporan validasi menandainya over. Izin: curriculum_structure.update.
//	@Tags			Struktur Kurikulum
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string					true	"Allocation ID (UUID)"
//	@Param			school_id	query		string					false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			body		body		UpdateAllocationRequest	true	"JP baru"
//	@Success		200			{object}	response.SuccessBody{data=AllocationResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/curriculum-allocations/{id} [put]
func (h *Handler) UpdateAllocation(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolID(c)
	if err != nil {
		return err
	}
	var req UpdateAllocationRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdateAllocation(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Alokasi kurikulum diperbarui", res)
}

// DeleteAllocation godoc
//
//	@Summary		Hapus alokasi kurikulum
//	@Description	Tugas mengajar yang sudah ada tidak terhapus; mapel-kelas tersebut menjadi no_allocation di laporan validasi. Izin: curriculum_structure.delete.
//	@Tags			Struktur Kurikulum
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Allocation ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/curriculum-allocations/{id} [delete]
func (h *Handler) DeleteAllocation(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolID(c)
	if err != nil {
		return err
	}
	if err := h.service.DeleteAllocation(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Alokasi kurikulum dihapus", nil)
}

// ---- pembagian tugas mengajar ----

// ListAssignments godoc
//
//	@Summary		Daftar pembagian tugas mengajar
//	@Description	Tugas mengajar semester kerja, filter teacher_id, class_id, subject_id, grade_level. Izin: teaching_assignments.view.
//	@Tags			Pembagian Tugas Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			teacher_id		query		string	false	"Filter guru"
//	@Param			class_id		query		string	false	"Filter kelas"
//	@Param			subject_id		query		string	false	"Filter mapel"
//	@Param			grade_level		query		int		false	"Filter tingkat"
//	@Success		200				{object}	response.SuccessBody{data=AssignmentListResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody	"SEMESTER_NOT_FOUND"
//	@Router			/teaching-assignments [get]
func (h *Handler) ListAssignments(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	var f AssignmentFilter
	if f.TeacherID, err = validator.QueryUUID(c, "teacher_id"); err != nil {
		return err
	}
	if f.ClassID, err = validator.QueryUUID(c, "class_id"); err != nil {
		return err
	}
	if f.SubjectID, err = validator.QueryUUID(c, "subject_id"); err != nil {
		return err
	}
	if f.GradeLevel, err = queryGrade(c); err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.ListAssignments(c.UserContext(), actor, f, school, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// MyAssignments godoc
//
//	@Summary		Tugas mengajar saya
//	@Description	Tugas mengajar guru yang login pada semester kerja. Izin: my_teaching_load.view.
//	@Tags			Pembagian Tugas Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=AssignmentListResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/teaching-assignments/me [get]
func (h *Handler) MyAssignments(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.MyAssignments(c.UserContext(), actor, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Realization godoc
//
//	@Summary		Realisasi vs rencana JP
//	@Description	Per tugas mengajar semester kerja: rencana = JP/minggu × minggu efektif (hari sekolah dari awal semester sampai until dibagi hari kerja per minggu), terlaksana = jumlah JP jurnal (jam akhir - jam awal + 1). Juga ketidakcocokan jadwal mengajar (JP terjadwal per minggu vs JP ditugaskan, termasuk jadwal tanpa tugas) dan jurnal di luar tugas mengajar. Izin: teaching_assignments.view.
//	@Tags			Pembagian Tugas Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			teacher_id		query		string	false	"Satu guru"
//	@Param			until			query		string	false	"Sampai tanggal YYYY-MM-DD (bawaan hari ini, maks akhir semester)"
//	@Success		200				{object}	response.SuccessBody{data=RealizationResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/teaching-assignments/realization [get]
func (h *Handler) Realization(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	teacher, err := validator.QueryUUID(c, "teacher_id")
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.Realization(c.UserContext(), actor, school, teacher, c.Query("until"), q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// MyRealization godoc
//
//	@Summary		Realisasi JP saya
//	@Description	Seperti realisasi vs rencana JP, untuk tugas mengajar guru yang login. Izin: my_teaching_load.view.
//	@Tags			Pembagian Tugas Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			until			query		string	false	"Sampai tanggal YYYY-MM-DD (bawaan hari ini, maks akhir semester)"
//	@Success		200				{object}	response.SuccessBody{data=RealizationResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/teaching-assignments/me/realization [get]
func (h *Handler) MyRealization(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.MyRealization(c.UserContext(), actor, c.Query("until"), q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// GetAssignment godoc
//
//	@Summary		Detail tugas mengajar
//	@Description	Izin: teaching_assignments.view.
//	@Tags			Pembagian Tugas Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Assignment ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=AssignmentResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/teaching-assignments/{id} [get]
func (h *Handler) GetAssignment(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolID(c)
	if err != nil {
		return err
	}
	res, err := h.service.GetAssignment(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// CreateAssignment godoc
//
//	@Summary		Tambah tugas mengajar
//	@Description	Guru × kelas × mapel × JP/minggu pada semester kerja. Guru harus pengguna aktif ber-role teacher di sekolah yang sama; kelas dari tahun pelajaran semester; mapel aktif. Total JP mapel di satu kelas (semua guru) tidak boleh melebihi alokasi kurikulum tingkat kelas itu (bila ada). role kosong = main bila belum ada guru utama, selain itu team. Kode error: NOT_A_TEACHER, CLASS_NOT_IN_SEMESTER, SUBJECT_NOT_USABLE, ALLOCATION_EXCEEDED (422); ASSIGNMENT_EXISTS, MAIN_TEACHER_EXISTS (409). Hanya pengguna sekolah. Izin: teaching_assignments.create.
//	@Tags			Pembagian Tugas Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string				false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string				false	"Alternatif semester_id"
//	@Param			body			body		AssignmentRequest	true	"Tugas mengajar"
//	@Success		201				{object}	response.SuccessBody{data=AssignmentResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/teaching-assignments [post]
func (h *Handler) CreateAssignment(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	var req AssignmentRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.CreateAssignment(c.UserContext(), actor, school, req, q, hd)
	if err != nil {
		return err
	}
	return response.Created(c, "Tugas mengajar ditambahkan", res)
}

// BulkCreate godoc
//
//	@Summary		Tambah banyak tugas mengajar
//	@Description	Semua atau tidak sama sekali (maks 500 butir). Butir divalidasi berurutan seperti tambah satu (alokasi kurikulum memperhitungkan butir sebelumnya); error per butir di field items[i]. Izin: teaching_assignments.create.
//	@Tags			Pembagian Tugas Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string					false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string					false	"Alternatif semester_id"
//	@Param			body			body		BulkAssignmentRequest	true	"Daftar tugas mengajar"
//	@Success		201				{object}	response.SuccessBody{data=BulkAssignmentResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Router			/teaching-assignments/bulk [post]
func (h *Handler) BulkCreate(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	var req BulkAssignmentRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.BulkCreate(c.UserContext(), actor, school, req, q, hd)
	if err != nil {
		return err
	}
	return response.Created(c, "Tugas mengajar ditambahkan", res)
}

// UpdateAssignment godoc
//
//	@Summary		Ubah tugas mengajar
//	@Description	Mengubah guru, JP, peran, atau catatan (field kosong tidak diubah); kelas dan mapel tetap. Pemeriksaan sama seperti tambah. Izin: teaching_assignments.update.
//	@Tags			Pembagian Tugas Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string					true	"Assignment ID (UUID)"
//	@Param			body	body		UpdateAssignmentRequest	true	"Perubahan"
//	@Success		200		{object}	response.SuccessBody{data=AssignmentResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Failure		422		{object}	response.ErrorBody
//	@Router			/teaching-assignments/{id} [put]
func (h *Handler) UpdateAssignment(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolID(c)
	if err != nil {
		return err
	}
	var req UpdateAssignmentRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdateAssignment(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Tugas mengajar diperbarui", res)
}

// DeleteAssignment godoc
//
//	@Summary		Hapus tugas mengajar
//	@Description	Izin: teaching_assignments.delete.
//	@Tags			Pembagian Tugas Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Assignment ID (UUID)"
//	@Success		200	{object}	response.SuccessBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/teaching-assignments/{id} [delete]
func (h *Handler) DeleteAssignment(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolID(c)
	if err != nil {
		return err
	}
	if err := h.service.DeleteAssignment(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Tugas mengajar dihapus", nil)
}

// Validation godoc
//
//	@Summary		Laporan validasi pembagian tugas
//	@Description	Mapel-kelas dari struktur kurikulum yang belum ada gurunya (unassigned), kurang (under) atau lebih (over) JP, serta mapel-kelas yang diajar tanpa alokasi (no_allocation). all=true menyertakan yang sudah lengkap (complete). Izin: teaching_assignments.view.
//	@Tags			Pembagian Tugas Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			all				query		bool	false	"Sertakan mapel-kelas yang lengkap"
//	@Success		200				{object}	response.SuccessBody{data=ValidationResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/teaching-assignments/validation [get]
func (h *Handler) Validation(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.Validation(c.UserContext(), actor, school, c.QueryBool("all"), q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Matrix godoc
//
//	@Summary		Matriks kelas × mapel
//	@Description	Setiap sel: alokasi, JP terbagi, status, dan guru (guru utama lebih dulu). Izin: teaching_assignments.view.
//	@Tags			Pembagian Tugas Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=MatrixResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/teaching-assignments/matrix [get]
func (h *Handler) Matrix(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.Matrix(c.UserContext(), actor, school, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

func (h *Handler) copy(c *fiber.Ctx, apply bool) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	var req CopyRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	if req.SchoolID == nil {
		req.SchoolID = school
	}
	q, hd := semester(c)
	res, err := h.service.Copy(c.UserContext(), actor, req, q, hd, apply)
	if err != nil {
		return err
	}
	msg := "Pratinjau salin semester"
	if apply {
		msg = "Salin semester selesai"
	}
	return response.OK(c, msg, res)
}

// PreviewCopy godoc
//
//	@Summary		Pratinjau salin semester
//	@Description	Hasil sama persis dengan salin, tetapi tidak disimpan. Tetap boleh saat produk Administrasi tidak aktif. Izin: teaching_assignments.create.
//	@Tags			Pembagian Tugas Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string		false	"Semester tujuan (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string		false	"Alternatif semester_id"
//	@Param			body			body		CopyRequest	true	"Semester asal"
//	@Success		200				{object}	response.SuccessBody{data=CopyReport}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Failure		404				{object}	response.ErrorBody
//	@Router			/teaching-assignments/copy/preview [post]
func (h *Handler) PreviewCopy(c *fiber.Ctx) error { return h.copy(c, false) }

// Copy godoc
//
//	@Summary		Salin pembagian tugas dari semester lain
//	@Description	Menyalin tugas mengajar (dan tugas tambahan bila include_duties, bawaan true) dari source_semester_id ke semester kerja. Satu tahun pelajaran: kelas sama. Lintas tahun: kelas dipetakan berdasarkan nama kelas; yang tidak ada di tahun tujuan dilaporkan di unmapped_classes. Butir yang bentrok (sudah ada, guru utama ganda, guru/mapel nonaktif, melebihi alokasi) dilewati dengan alasan. Izin: teaching_assignments.create.
//	@Tags			Pembagian Tugas Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string		false	"Semester tujuan (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string		false	"Alternatif semester_id"
//	@Param			body			body		CopyRequest	true	"Semester asal"
//	@Success		200				{object}	response.SuccessBody{data=CopyReport}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404				{object}	response.ErrorBody
//	@Router			/teaching-assignments/copy [post]
func (h *Handler) Copy(c *fiber.Ctx) error { return h.copy(c, true) }

// ImportTemplate godoc
//
//	@Summary		Unduh template impor pembagian tugas
//	@Description	File .xlsx: sheet isian (guru, kelas, mapel, jp, peran, catatan) dan sheet Referensi berisi guru aktif, kelas tahun pelajaran semester kerja, dan mapel aktif. Izin: teaching_assignments.view.
//	@Tags			Pembagian Tugas Mengajar
//	@Produce		application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
//	@Security		BearerAuth
//	@Param			school_id		query	string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query	string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header	string	false	"Alternatif semester_id"
//	@Success		200				{file}	binary
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/teaching-assignments/import/template [get]
func (h *Handler) ImportTemplate(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	f, err := h.service.ImportTemplate(c.UserContext(), actor, school, q, hd)
	if err != nil {
		return err
	}
	return sendFile(c, f)
}

func (h *Handler) importFile(c *fiber.Ctx, apply bool) error {
	actor, school, err := actorSchool(c)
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
	q, hd := semester(c)
	report, err := h.service.Import(c.UserContext(), actor, school, f, q, hd, apply)
	if err != nil {
		return err
	}
	msg := "Pratinjau impor"
	if apply {
		msg = "Impor selesai"
	}
	return response.OK(c, msg, report)
}

// PreviewImport godoc
//
//	@Summary		Pratinjau impor pembagian tugas
//	@Description	Hasil per baris sama persis dengan impor, tetapi tidak disimpan. Tetap boleh saat produk Administrasi tidak aktif. Izin: teaching_assignments.create.
//	@Tags			Pembagian Tugas Mengajar
//	@Accept			multipart/form-data
//	@Produce		json
//	@Security		BearerAuth
//	@Param			file			formData	file	true	"File Excel .xlsx"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=ImportReport}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/teaching-assignments/import/preview [post]
func (h *Handler) PreviewImport(c *fiber.Ctx) error { return h.importFile(c, false) }

// Import godoc
//
//	@Summary		Impor pembagian tugas dari Excel
//	@Description	Unggah .xlsx (maks 5 MB, 2000 baris) sesuai template. Setiap baris diproses seperti tambah tugas mengajar dalam savepoint sendiri: baris gagal tidak membatalkan baris lain, dan alokasi kurikulum memperhitungkan baris sebelumnya. Laporan berisi status per baris (created/failed) beserta alasannya. Izin: teaching_assignments.create.
//	@Tags			Pembagian Tugas Mengajar
//	@Accept			multipart/form-data
//	@Produce		json
//	@Security		BearerAuth
//	@Param			file			formData	file	true	"File Excel .xlsx"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=ImportReport}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Router			/teaching-assignments/import [post]
func (h *Handler) Import(c *fiber.Ctx) error { return h.importFile(c, true) }

// ExportSK godoc
//
//	@Summary		Lampiran SK Pembagian Tugas Mengajar
//	@Description	PDF (A4 landscape) atau Excel: per guru mapel, kelas, JP, tugas tambahan, dan total JP; kop dari nama sekolah. Isian SK dari parameter; yang kosong diambil dari pengaturan Administrasi (kepala sekolah, NIP, kota) lalu data sekolah. sk_date kosong = hari ini. Izin: teaching_assignments.view.
//	@Tags			Pembagian Tugas Mengajar
//	@Produce		application/pdf
//	@Produce		application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
//	@Security		BearerAuth
//	@Param			school_id		query	string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query	string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header	string	false	"Alternatif semester_id"
//	@Param			format			query	string	false	"pdf (bawaan) atau xlsx"
//	@Param			sk_number		query	string	false	"Nomor SK"
//	@Param			sk_date			query	string	false	"Tanggal SK (YYYY-MM-DD)"
//	@Param			principal_name	query	string	false	"Nama kepala sekolah"
//	@Param			principal_nip	query	string	false	"NIP kepala sekolah"
//	@Param			city			query	string	false	"Kota penetapan"
//	@Success		200				{file}	binary
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/teaching-assignments/export/sk [get]
func (h *Handler) ExportSK(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	p := SKParams{Number: c.Query("sk_number"), Date: c.Query("sk_date"), PrincipalName: c.Query("principal_name"),
		PrincipalNIP: c.Query("principal_nip"), City: c.Query("city")}
	var fields []apperror.FieldError
	for _, x := range []struct {
		field, value string
		max          int
	}{{"sk_number", p.Number, 100}, {"principal_name", p.PrincipalName, 150}, {"principal_nip", p.PrincipalNIP, 30}, {"city", p.City, 100}} {
		if len([]rune(x.value)) > x.max {
			fields = append(fields, apperror.FieldError{Field: x.field, Message: "maksimal " + strconv.Itoa(x.max) + " karakter"})
		}
	}
	if len(fields) > 0 {
		return apperror.Validation(fields)
	}
	q, hd := semester(c)
	f, err := h.service.ExportSK(c.UserContext(), actor, school, strings.ToLower(c.Query("format")), p, q, hd)
	if err != nil {
		return err
	}
	return sendFile(c, f)
}

// ---- tugas tambahan ----

// ListDutyTypes godoc
//
//	@Summary		Daftar jenis tugas tambahan
//	@Description	Preset tugas tambahan sekolah (mis. Wali Kelas = 2 JP); ekuivalensi ditentukan sekolah. Izin: additional_duties.view.
//	@Tags			Tugas Tambahan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=[]DutyTypeResponse}
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/duty-types [get]
func (h *Handler) ListDutyTypes(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	res, err := h.service.ListDutyTypes(c.UserContext(), actor, school)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// CreateDutyType godoc
//
//	@Summary		Tambah jenis tugas tambahan
//	@Description	Nama unik per sekolah (409). Izin: additional_duties.create.
//	@Tags			Tugas Tambahan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		DutyTypeRequest	true	"Jenis tugas"
//	@Success		201		{object}	response.SuccessBody{data=DutyTypeResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/duty-types [post]
func (h *Handler) CreateDutyType(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req DutyTypeRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.CreateDutyType(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Jenis tugas tambahan ditambahkan", res)
}

// UpdateDutyType godoc
//
//	@Summary		Ubah jenis tugas tambahan
//	@Description	Mengubah nama, ekuivalensi bawaan, atau status aktif. Tugas tambahan yang sudah dibuat tidak ikut berubah. Izin: additional_duties.update.
//	@Tags			Tugas Tambahan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string			true	"Duty type ID (UUID)"
//	@Param			body	body		DutyTypeRequest	true	"Jenis tugas"
//	@Success		200		{object}	response.SuccessBody{data=DutyTypeResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/duty-types/{id} [put]
func (h *Handler) UpdateDutyType(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req DutyTypeRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdateDutyType(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Jenis tugas tambahan diperbarui", res)
}

// DeleteDutyType godoc
//
//	@Summary		Hapus jenis tugas tambahan
//	@Description	Hanya yang belum dipakai; yang sudah dipakai 409 IN_USE (nonaktifkan saja). Izin: additional_duties.delete.
//	@Tags			Tugas Tambahan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Duty type ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/duty-types/{id} [delete]
func (h *Handler) DeleteDutyType(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolID(c)
	if err != nil {
		return err
	}
	if err := h.service.DeleteDutyType(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Jenis tugas tambahan dihapus", nil)
}

// ListDuties godoc
//
//	@Summary		Daftar tugas tambahan
//	@Description	Tugas tambahan guru pada semester kerja, filter teacher_id. Izin: additional_duties.view.
//	@Tags			Tugas Tambahan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Param			teacher_id		query		string	false	"Filter guru"
//	@Success		200				{object}	response.SuccessBody{data=DutyListResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/additional-duties [get]
func (h *Handler) ListDuties(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	teacher, err := validator.QueryUUID(c, "teacher_id")
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.ListDuties(c.UserContext(), actor, school, teacher, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// CreateDuty godoc
//
//	@Summary		Tambah tugas tambahan
//	@Description	Tugas tambahan guru pada semester kerja. Bila duty_type_id diisi, name dan equivalent_hours bawaan dari preset (boleh ditimpa). Guru harus aktif ber-role teacher (422 NOT_A_TEACHER); nama ganda untuk guru yang sama 409 DUTY_EXISTS. Hanya pengguna sekolah. Izin: additional_duties.create.
//	@Tags			Tugas Tambahan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string		false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string		false	"Alternatif semester_id"
//	@Param			body			body		DutyRequest	true	"Tugas tambahan"
//	@Success		201				{object}	response.SuccessBody{data=DutyResponse}
//	@Failure		400				{object}	response.ErrorBody
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		409				{object}	response.ErrorBody
//	@Failure		422				{object}	response.ErrorBody
//	@Router			/additional-duties [post]
func (h *Handler) CreateDuty(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	var req DutyRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.CreateDuty(c.UserContext(), actor, school, req, q, hd)
	if err != nil {
		return err
	}
	return response.Created(c, "Tugas tambahan ditambahkan", res)
}

// UpdateDuty godoc
//
//	@Summary		Ubah tugas tambahan
//	@Description	Mengubah nama, ekuivalensi JP, atau catatan. Izin: additional_duties.update.
//	@Tags			Tugas Tambahan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string				true	"Duty ID (UUID)"
//	@Param			body	body		UpdateDutyRequest	true	"Perubahan"
//	@Success		200		{object}	response.SuccessBody{data=DutyResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/additional-duties/{id} [put]
func (h *Handler) UpdateDuty(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolID(c)
	if err != nil {
		return err
	}
	var req UpdateDutyRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdateDuty(c.UserContext(), actor, school, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Tugas tambahan diperbarui", res)
}

// DeleteDuty godoc
//
//	@Summary		Hapus tugas tambahan
//	@Description	Izin: additional_duties.delete.
//	@Tags			Tugas Tambahan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Duty ID (UUID)"
//	@Success		200	{object}	response.SuccessBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/additional-duties/{id} [delete]
func (h *Handler) DeleteDuty(c *fiber.Ctx) error {
	actor, school, id, err := actorSchoolID(c)
	if err != nil {
		return err
	}
	if err := h.service.DeleteDuty(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Tugas tambahan dihapus", nil)
}

// ---- rekap beban ----

// Workload godoc
//
//	@Summary		Rekap beban mengajar
//	@Description	Per guru: JP mengajar + ekuivalensi tugas tambahan, ditandai terhadap ambang sekolah (bawaan 24–40 JP): below, ok, above. Guru aktif tanpa tugas tetap tampil. Izin: workload_recap.view.
//	@Tags			Beban Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id		query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=WorkloadResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/workload [get]
func (h *Handler) Workload(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.Workload(c.UserContext(), actor, school, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// ExportWorkload godoc
//
//	@Summary		Ekspor rekap beban mengajar (Excel)
//	@Description	Sheet Rekap (per guru), Rincian (tugas mengajar), dan Tugas Tambahan. Izin: workload_recap.view.
//	@Tags			Beban Mengajar
//	@Produce		application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
//	@Security		BearerAuth
//	@Param			school_id		query	string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			semester_id		query	string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header	string	false	"Alternatif semester_id"
//	@Success		200				{file}	binary
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/workload/export [get]
func (h *Handler) ExportWorkload(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	f, err := h.service.ExportWorkload(c.UserContext(), actor, school, q, hd)
	if err != nil {
		return err
	}
	return sendFile(c, f)
}

// MyWorkload godoc
//
//	@Summary		Beban mengajar saya
//	@Description	Tugas mengajar, tugas tambahan, total JP, dan status terhadap ambang sekolah untuk guru yang login. Izin: my_teaching_load.view.
//	@Tags			Beban Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			semester_id		query		string	false	"Semester kerja (bawaan: semester aktif)"
//	@Param			X-Semester-ID	header		string	false	"Alternatif semester_id"
//	@Success		200				{object}	response.SuccessBody{data=MyWorkloadResponse}
//	@Failure		401				{object}	response.ErrorBody
//	@Failure		403				{object}	response.ErrorBody
//	@Router			/workload/me [get]
func (h *Handler) MyWorkload(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q, hd := semester(c)
	res, err := h.service.MyWorkload(c.UserContext(), actor, q, hd)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// GetSettings godoc
//
//	@Summary		Pengaturan Administrasi
//	@Description	Ambang beban mengajar (bawaan 24–40 JP) dan data penandatangan SK. Izin: workload_recap.view.
//	@Tags			Beban Mengajar
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=SettingsResponse}
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/workload/settings [get]
func (h *Handler) GetSettings(c *fiber.Ctx) error {
	actor, school, err := actorSchool(c)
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
//	@Summary		Ubah pengaturan Administrasi
//	@Description	min_weekly_hours ≤ max_weekly_hours (0–80). Izin: workload_recap.update.
//	@Tags			Beban Mengajar
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		SettingsRequest	true	"Pengaturan"
//	@Success		200		{object}	response.SuccessBody{data=SettingsResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody	"Termasuk PRODUCT_INACTIVE"
//	@Router			/workload/settings [put]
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
	return response.OK(c, "Pengaturan disimpan", res)
}
