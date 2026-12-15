package user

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

// Handler adalah lapisan HTTP modul user.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// List godoc
//
//	@Summary		Daftar user
//	@Description	User platform melihat semua user (atau satu sekolah dengan school_id); user sekolah hanya user di sekolahnya. Izin: users.view.
//	@Tags			Users
//	@Produce		json
//	@Security		BearerAuth
//	@Param			page		query		int		false	"Nomor halaman"					default(1)	minimum(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)	minimum(1)	maximum(100)
//	@Param			search		query		string	false	"Cari nama, username, atau email"
//	@Param			school_id	query		string	false	"Filter sekolah (khusus pengguna platform)"
//	@Param			role_id		query		string	false	"Filter role"
//	@Param			is_active	query		bool	false	"Filter status aktif"
//	@Success		200			{object}	response.SuccessBody{data=[]UserResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/users [get]
func (h *Handler) List(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q := ListQuery{Search: c.Query("search")}
	if q.SchoolID, err = queryUUID(c, "school_id"); err != nil {
		return err
	}
	if q.RoleID, err = queryUUID(c, "role_id"); err != nil {
		return err
	}
	if raw := c.Query("is_active"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "is_active", Message: "harus true atau false"}})
		}
		q.IsActive = &v
	}
	p := pagination.FromQuery(c)
	q.Page, q.Limit = p.Page, p.Limit

	items, meta, err := h.service.List(c.UserContext(), actor, q)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

// TeacherOptions godoc
//
//	@Summary		Pilihan guru
//	@Description	Semua guru aktif (pemegang role sistem teacher) di satu sekolah, urut nama, tanpa paginasi; hanya id, nama, dan username. Izin: view pada salah satu dari classes, teaching_assignments, additional_duties, teaching_schedules, atau journal_reports.
//	@Tags			Users
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=[]TeacherOption}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody	"school_id sekolah lain"
//	@Router			/teachers/options [get]
func (h *Handler) TeacherOptions(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	school, err := queryUUID(c, "school_id")
	if err != nil {
		return err
	}
	res, err := h.service.TeacherOptions(c.UserContext(), actor, school)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Get godoc
//
//	@Summary	Detail user
//	@Tags		Users
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id	path		string	true	"User ID (UUID)"
//	@Success	200	{object}	response.SuccessBody{data=UserResponse}
//	@Failure	400	{object}	response.ErrorBody
//	@Failure	401	{object}	response.ErrorBody
//	@Failure	403	{object}	response.ErrorBody
//	@Failure	404	{object}	response.ErrorBody
//	@Router		/users/{id} [get]
func (h *Handler) Get(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	res, err := h.service.GetByID(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Create godoc
//
//	@Summary		Buat user baru
//	@Description	Admin menentukan sekolah, role, dan password awal. Akun baru wajib mengganti password saat login pertama. Role pertama menjadi default bila default_role_id kosong. Izin: users.create.
//	@Tags			Users
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		CreateUserRequest	true	"Data user"
//	@Success		201		{object}	response.SuccessBody{data=UserResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/users [post]
func (h *Handler) Create(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req CreateUserRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Create(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "User berhasil dibuat", res)
}

// Update godoc
//
//	@Summary		Ubah user
//	@Description	Mengganti data dan seluruh role user. Tidak dapat menonaktifkan diri sendiri atau super_admin aktif terakhir. Izin: users.update.
//	@Tags			Users
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string				true	"User ID (UUID)"
//	@Param			body	body		UpdateUserRequest	true	"Data user"
//	@Success		200		{object}	response.SuccessBody{data=UserResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/users/{id} [put]
func (h *Handler) Update(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	var req UpdateUserRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Update(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "User berhasil diperbarui", res)
}

// Delete godoc
//
//	@Summary		Hapus user (soft delete)
//	@Description	Tidak dapat menghapus akun sendiri atau super_admin aktif terakhir. Izin: users.delete.
//	@Tags			Users
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"User ID (UUID)"
//	@Success		200	{object}	response.SuccessBody
//	@Failure		400	{object}	response.ErrorBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/users/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, id, err := actorAndID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, id); err != nil {
		return err
	}
	return response.OK(c, "User berhasil dihapus", nil)
}

func actorAndID(c *fiber.Ctx) (identity.Identity, uuid.UUID, error) {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return actor, uuid.Nil, err
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return actor, uuid.Nil, apperror.BadRequest("ID tidak valid")
	}
	return actor, id, nil
}

func queryUUID(c *fiber.Ctx, key string) (*uuid.UUID, error) {
	raw := c.Query(key)
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: key, Message: "harus berupa UUID yang valid"}})
	}
	return &id, nil
}
