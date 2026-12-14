package auditlog

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul audit log.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

// PlatformList godoc
//
//	@Summary		Audit log platform
//	@Description	Jejak aksi penting semua sekolah dan aksi platform (paket, pelunasan, langganan, event ujian, nilai, penugasan, verifikasi perangkat, hak akses, impersonasi), terbaru dulu. scope=platform: hanya aksi tanpa sekolah. Tanggal from/to dalam WIB, inklusif. Hanya pengguna platform. Izin: platform_audit_logs.view.
//	@Tags			Platform: Konsol
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id				query		string	false	"Sekolah"
//	@Param			scope					query		string	false	"platform = hanya aksi tanpa sekolah"
//	@Param			actor_user_id			query		string	false	"Pelaku"
//	@Param			impersonator_user_id	query		string	false	"Pengguna platform yang menyamar"
//	@Param			entity_type				query		string	false	"Jenis entitas, mis. invoice"
//	@Param			entity_id				query		string	false	"ID entitas"
//	@Param			action					query		string	false	"Aksi persis, mis. invoice.mark_paid"
//	@Param			action_prefix			query		string	false	"Awalan aksi, mis. exam_event."
//	@Param			from					query		string	false	"Sejak tanggal (YYYY-MM-DD, WIB)"
//	@Param			to						query		string	false	"Sampai tanggal (YYYY-MM-DD, WIB, inklusif)"
//	@Param			page					query		int		false	"Nomor halaman"					default(1)
//	@Param			limit					query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200						{object}	response.SuccessBody{data=[]LogResponse,meta=pagination.Meta}
//	@Failure		400						{object}	response.ErrorBody
//	@Failure		401						{object}	response.ErrorBody
//	@Failure		403						{object}	response.ErrorBody
//	@Router			/platform/audit-logs [get]
func (h *Handler) PlatformList(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q, err := parseQuery(c)
	if err != nil {
		return err
	}
	rows, meta, err := h.service.PlatformList(c.UserContext(), actor, q)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", rows, meta)
}

// SchoolList godoc
//
//	@Summary		Audit log sekolah
//	@Description	Jejak aksi penting di sekolah sendiri (termasuk aksi platform terhadap sekolah ini, mis. pelunasan dan impersonasi), terbaru dulu. Pengguna platform wajib mengisi school_id. Tanggal from/to dalam WIB, inklusif. Izin: audit_logs.view.
//	@Tags			Audit Log
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id				query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			actor_user_id			query		string	false	"Pelaku"
//	@Param			impersonator_user_id	query		string	false	"Pengguna platform yang menyamar"
//	@Param			entity_type				query		string	false	"Jenis entitas"
//	@Param			entity_id				query		string	false	"ID entitas"
//	@Param			action					query		string	false	"Aksi persis"
//	@Param			action_prefix			query		string	false	"Awalan aksi"
//	@Param			from					query		string	false	"Sejak tanggal (YYYY-MM-DD, WIB)"
//	@Param			to						query		string	false	"Sampai tanggal (YYYY-MM-DD, WIB, inklusif)"
//	@Param			page					query		int		false	"Nomor halaman"					default(1)
//	@Param			limit					query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200						{object}	response.SuccessBody{data=[]LogResponse,meta=pagination.Meta}
//	@Failure		400						{object}	response.ErrorBody
//	@Failure		401						{object}	response.ErrorBody
//	@Failure		403						{object}	response.ErrorBody
//	@Failure		404						{object}	response.ErrorBody
//	@Router			/audit-logs [get]
func (h *Handler) SchoolList(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	q, err := parseQuery(c)
	if err != nil {
		return err
	}
	rows, meta, err := h.service.SchoolList(c.UserContext(), actor, q)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", rows, meta)
}

func parseQuery(c *fiber.Ctx) (Query, error) {
	q := Query{Scope: c.Query("scope"), EntityType: c.Query("entity_type"), EntityID: c.Query("entity_id"),
		Action: c.Query("action"), ActionPrefix: c.Query("action_prefix"), From: c.Query("from"), To: c.Query("to")}
	var err error
	if q.SchoolID, err = validator.QueryUUID(c, "school_id"); err != nil {
		return q, err
	}
	if q.ActorUserID, err = validator.QueryUUID(c, "actor_user_id"); err != nil {
		return q, err
	}
	if q.ImpersonatorID, err = validator.QueryUUID(c, "impersonator_user_id"); err != nil {
		return q, err
	}
	p := pagination.FromQuery(c)
	q.Page, q.Limit = p.Page, p.Limit
	return q, nil
}
