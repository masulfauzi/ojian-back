package billing

import (
	"slices"

	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul billing.
type Handler struct {
	service  *Service
	validate *validator.Validator
}

func NewHandler(service *Service, validate *validator.Validator) *Handler {
	return &Handler{service: service, validate: validate}
}

// ---- sekolah ----

// Products godoc
//
//	@Summary		Status produk sekolah
//	@Description	Status setiap produk: core (gratis), admin dan learning (per semester: active/trial/grace/expired/none, langganan pending, paket berlaku), exam (per event, jatah trial). Produk tidak aktif = read-only. Izin: billing.view.
//	@Tags			Langganan & Tagihan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=[]ProductStatusResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/billing/products [get]
func (h *Handler) Products(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	school, err := validator.QueryUUID(c, "school_id")
	if err != nil {
		return err
	}
	res, err := h.service.Products(c.UserContext(), actor, school)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Entitlements godoc
//
//	@Summary		Riwayat langganan sekolah
//	@Description	Entitlement sekolah (trial, langganan berbayar, manual), terbaru dulu. Izin: billing.view.
//	@Tags			Langganan & Tagihan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			product		query		string	false	"admin | learning | exam"
//	@Param			status		query		string	false	"pending | active | expired | cancelled"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]EntitlementResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/billing/entitlements [get]
func (h *Handler) Entitlements(c *fiber.Ctx) error {
	q, err := entitlementQuery(c)
	if err != nil {
		return err
	}
	actor, _ := middleware.MustCurrentUser(c)
	if actor.IsPlatform() && q.SchoolID == nil {
		return apperror.Validation([]apperror.FieldError{{Field: "school_id", Message: "wajib diisi untuk pengguna platform"}})
	}
	return h.entitlements(c, q)
}

// RequestSubscription godoc
//
//	@Summary		Ajukan langganan semester
//	@Description	Membuat langganan pending dan invoice (belum dibayar) untuk produk admin/learning pada semester (bawaan: semester aktif). Kuantitas mengikuti paket aktif: learning = siswa aktif sekolah (minimal limits.min_quantity), admin = tarif tetap per sekolah. Produk aktif setelah invoice ditandai lunas. Hanya pengguna sekolah. Izin: billing.create.
//	@Tags			Langganan & Tagihan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		SubscriptionRequest	true	"Produk dan semester"
//	@Success		201		{object}	response.SuccessBody{data=SubscriptionResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/billing/subscriptions [post]
func (h *Handler) RequestSubscription(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req SubscriptionRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.RequestSubscription(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Langganan diajukan; silakan lakukan pembayaran invoice", res)
}

// Invoices godoc
//
//	@Summary		Invoice sekolah
//	@Description	Invoice sekolah sendiri, terbaru dulu. Izin: billing.view.
//	@Tags			Langganan & Tagihan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Param			status		query		string	false	"unpaid | paid | void"
//	@Param			kind		query		string	false	"subscription | exam_event | exam_event_addon"
//	@Param			exam_event_id	query		string	false	"Event ujian: invoice awal dan peserta tambahannya"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]InvoiceResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/billing/invoices [get]
func (h *Handler) Invoices(c *fiber.Ctx) error {
	q, err := invoiceQuery(c)
	if err != nil {
		return err
	}
	actor, _ := middleware.MustCurrentUser(c)
	if actor.IsPlatform() && q.SchoolID == nil {
		return apperror.Validation([]apperror.FieldError{{Field: "school_id", Message: "wajib diisi untuk pengguna platform"}})
	}
	return h.invoices(c, q)
}

// Invoice godoc
//
//	@Summary		Detail invoice
//	@Description	Beserta rincian baris. Pengguna sekolah hanya invoice sekolahnya. Izin: billing.view atau platform_invoices.view.
//	@Tags			Langganan & Tagihan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Invoice ID (UUID)"
//	@Success		200	{object}	response.SuccessBody{data=InvoiceResponse}
//	@Failure		400	{object}	response.ErrorBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/billing/invoices/{id} [get]
func (h *Handler) Invoice(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.service.Invoice(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// InvoicePDF godoc
//
//	@Summary		Unduh invoice (PDF)
//	@Description	Invoice A4 dalam PDF (status lunas/batal tercetak). Izin: billing.view atau platform_invoices.view.
//	@Tags			Langganan & Tagihan
//	@Produce		application/pdf
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Invoice ID (UUID)"
//	@Success		200	{file}		binary
//	@Failure		400	{object}	response.ErrorBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/billing/invoices/{id}/pdf [get]
func (h *Handler) InvoicePDF(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	data, name, err := h.service.InvoicePDF(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, "application/pdf")
	c.Set(fiber.HeaderContentDisposition, `attachment; filename="`+name+`"`)
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Send(data)
}

// ---- platform: paket ----

// ListPlans godoc
//
//	@Summary		Daftar paket harga
//	@Description	Semua paket (aktif dan nonaktif). Hanya pengguna platform. Izin: platform_plans.view.
//	@Tags			Platform: Penagihan
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.SuccessBody{data=[]PlanResponse}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Router			/platform/plans [get]
func (h *Handler) ListPlans(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	res, err := h.service.ListPlans(c.UserContext(), actor)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// GetPlan godoc
//
//	@Summary		Detail paket harga
//	@Tags			Platform: Penagihan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Plan ID (UUID)"
//	@Success		200	{object}	response.SuccessBody{data=PlanResponse}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/platform/plans/{id} [get]
func (h *Handler) GetPlan(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.service.GetPlan(c.UserContext(), actor, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// CreatePlan godoc
//
//	@Summary		Buat paket harga
//	@Description	Mode penagihan mengikuti produk (exam = per_participant, lainnya = semester). limits.quantity: flat | active_students (admin/learning), participants (exam); limits.min_quantity opsional. Paling banyak satu paket aktif per produk. Izin: platform_plans.create.
//	@Tags			Platform: Penagihan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		PlanRequest	true	"Data paket"
//	@Success		201		{object}	response.SuccessBody{data=PlanResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/platform/plans [post]
func (h *Handler) CreatePlan(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req PlanRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.CreatePlan(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Paket berhasil dibuat", res)
}

// UpdatePlan godoc
//
//	@Summary		Ubah paket harga
//	@Description	Produk tidak dapat diubah. Harga baru hanya berlaku untuk tagihan berikutnya. Izin: platform_plans.update.
//	@Tags			Platform: Penagihan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string		true	"Plan ID (UUID)"
//	@Param			body	body		PlanRequest	true	"Data paket"
//	@Success		200		{object}	response.SuccessBody{data=PlanResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/platform/plans/{id} [put]
func (h *Handler) UpdatePlan(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req PlanRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdatePlan(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Paket berhasil diperbarui", res)
}

// DeletePlan godoc
//
//	@Summary		Hapus paket harga
//	@Description	Hanya paket yang belum dipakai langganan; selain itu nonaktifkan. Izin: platform_plans.delete.
//	@Tags			Platform: Penagihan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id	path		string	true	"Plan ID (UUID)"
//	@Success		200	{object}	response.SuccessBody
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Failure		409	{object}	response.ErrorBody
//	@Router			/platform/plans/{id} [delete]
func (h *Handler) DeletePlan(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.service.DeletePlan(c.UserContext(), actor, id); err != nil {
		return err
	}
	return response.OK(c, "Paket berhasil dihapus", nil)
}

// ---- platform: invoice ----

// PlatformInvoices godoc
//
//	@Summary		Invoice semua sekolah
//	@Description	Filter sekolah, status, jenis, nomor/nama sekolah, dan tanggal terbit (WIB, inklusif). Hanya pengguna platform. Izin: platform_invoices.view.
//	@Tags			Platform: Penagihan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah"
//	@Param			status		query		string	false	"unpaid | paid | void"
//	@Param			kind		query		string	false	"subscription | exam_event | exam_event_addon"
//	@Param			exam_event_id	query		string	false	"Event ujian: invoice awal dan peserta tambahannya"
//	@Param			search		query		string	false	"Nomor invoice atau nama sekolah"
//	@Param			from		query		string	false	"Terbit sejak (YYYY-MM-DD)"
//	@Param			to			query		string	false	"Terbit sampai (YYYY-MM-DD)"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]InvoiceResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/platform/invoices [get]
func (h *Handler) PlatformInvoices(c *fiber.Ctx) error {
	if err := platformOnly(c); err != nil {
		return err
	}
	q, err := invoiceQuery(c)
	if err != nil {
		return err
	}
	q.Search, q.From, q.To = c.Query("search"), c.Query("from"), c.Query("to")
	return h.invoices(c, q)
}

// MarkPaid godoc
//
//	@Summary		Tandai invoice lunas
//	@Description	Konfirmasi pembayaran manual. Efek dalam satu transaksi: langganan aktif (subscription), event aktif (exam_event), atau siswa ditambahkan sebagai peserta (exam_event_addon). Idempoten: invoice yang sudah lunas dikembalikan apa adanya; invoice void ditolak. Izin: platform_invoices.update.
//	@Tags			Platform: Penagihan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string			true	"Invoice ID (UUID)"
//	@Param			body	body		MarkPaidRequest	false	"Bukti pembayaran"
//	@Success		200		{object}	response.SuccessBody{data=InvoiceResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/platform/invoices/{id}/mark-paid [post]
func (h *Handler) MarkPaid(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req MarkPaidRequest
	if len(c.Body()) > 0 {
		if err := h.validate.BindBody(c, &req); err != nil {
			return err
		}
	}
	res, err := h.service.MarkPaidManually(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Invoice ditandai lunas", res)
}

// Void godoc
//
//	@Summary		Batalkan invoice
//	@Description	Hanya invoice belum lunas. Langganan pending ikut dibatalkan; event yang menunggu pembayaran ikut dibatalkan. Izin: platform_invoices.update.
//	@Tags			Platform: Penagihan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string		true	"Invoice ID (UUID)"
//	@Param			body	body		VoidRequest	true	"Alasan"
//	@Success		200		{object}	response.SuccessBody{data=InvoiceResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/platform/invoices/{id}/void [post]
func (h *Handler) Void(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req VoidRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Void(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Invoice dibatalkan", res)
}

// ---- platform: entitlement ----

// PlatformEntitlements godoc
//
//	@Summary		Langganan semua sekolah
//	@Description	Filter sekolah, produk, status. Hanya pengguna platform. Izin: platform_entitlements.view.
//	@Tags			Platform: Penagihan
//	@Produce		json
//	@Security		BearerAuth
//	@Param			school_id	query		string	false	"Sekolah"
//	@Param			product		query		string	false	"admin | learning | exam"
//	@Param			status		query		string	false	"pending | active | expired | cancelled"
//	@Param			page		query		int		false	"Nomor halaman"					default(1)
//	@Param			limit		query		int		false	"Jumlah per halaman (maks 100)"	default(10)
//	@Success		200			{object}	response.SuccessBody{data=[]EntitlementResponse,meta=pagination.Meta}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Router			/platform/entitlements [get]
func (h *Handler) PlatformEntitlements(c *fiber.Ctx) error {
	if err := platformOnly(c); err != nil {
		return err
	}
	q, err := entitlementQuery(c)
	if err != nil {
		return err
	}
	return h.entitlements(c, q)
}

// Grant godoc
//
//	@Summary		Beri langganan manual
//	@Description	Entitlement aktif langsung (source manual) untuk admin/learning: per semester (semester_id) atau rentang tanggal (valid_from..valid_until, inklusif, zona waktu sekolah). Izin: platform_entitlements.create.
//	@Tags			Platform: Penagihan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		GrantRequest	true	"Data langganan"
//	@Success		201		{object}	response.SuccessBody{data=EntitlementResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/platform/entitlements [post]
func (h *Handler) Grant(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req GrantRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.Grant(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.Created(c, "Langganan manual diberikan", res)
}

// CancelEntitlement godoc
//
//	@Summary		Cabut langganan
//	@Description	Langganan pending atau aktif menjadi cancelled; invoice yang belum lunas ikut void. Izin: platform_entitlements.update.
//	@Tags			Platform: Penagihan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string						true	"Entitlement ID (UUID)"
//	@Param			body	body		CancelEntitlementRequest	false	"Alasan"
//	@Success		200		{object}	response.SuccessBody{data=EntitlementResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Failure		409		{object}	response.ErrorBody
//	@Router			/platform/entitlements/{id}/cancel [post]
func (h *Handler) CancelEntitlement(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var req CancelEntitlementRequest
	if len(c.Body()) > 0 {
		if err := h.validate.BindBody(c, &req); err != nil {
			return err
		}
	}
	res, err := h.service.CancelEntitlement(c.UserContext(), actor, id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Langganan dicabut", res)
}

// ---- helper ----

var (
	invoiceStatuses = []string{InvoiceUnpaid, InvoicePaid, InvoiceVoid}
	invoiceKinds    = []string{KindSubscription, KindExamEvent, KindExamAddon}
	entStatuses     = []string{StatusPending, StatusActive, StatusExpired, StatusCancelled}
	entProducts     = []string{"admin", "learning", "exam"}
)

func (h *Handler) invoices(c *fiber.Ctx, q InvoiceQuery) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	items, meta, err := h.service.Invoices(c.UserContext(), actor, q)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

func (h *Handler) entitlements(c *fiber.Ctx, q EntitlementQuery) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	items, meta, err := h.service.Entitlements(c.UserContext(), actor, q)
	if err != nil {
		return err
	}
	return response.Paginated(c, "OK", items, meta)
}

func invoiceQuery(c *fiber.Ctx) (InvoiceQuery, error) {
	school, err := validator.QueryUUID(c, "school_id")
	if err != nil {
		return InvoiceQuery{}, err
	}
	event, err := validator.QueryUUID(c, "exam_event_id")
	if err != nil {
		return InvoiceQuery{}, err
	}
	q := InvoiceQuery{SchoolID: school, ExamEventID: event, Status: c.Query("status"), Kind: c.Query("kind")}
	if q.Status != "" && !slices.Contains(invoiceStatuses, q.Status) {
		return q, apperror.Validation([]apperror.FieldError{{Field: "status", Message: "harus unpaid, paid, atau void"}})
	}
	if q.Kind != "" && !slices.Contains(invoiceKinds, q.Kind) {
		return q, apperror.Validation([]apperror.FieldError{{Field: "kind",
			Message: "harus subscription, exam_event, atau exam_event_addon"}})
	}
	p := pagination.FromQuery(c)
	q.Page, q.Limit = p.Page, p.Limit
	return q, nil
}

func entitlementQuery(c *fiber.Ctx) (EntitlementQuery, error) {
	school, err := validator.QueryUUID(c, "school_id")
	if err != nil {
		return EntitlementQuery{}, err
	}
	q := EntitlementQuery{SchoolID: school, Product: c.Query("product"), Status: c.Query("status")}
	if q.Status != "" && !slices.Contains(entStatuses, q.Status) {
		return q, apperror.Validation([]apperror.FieldError{{Field: "status",
			Message: "harus pending, active, expired, atau cancelled"}})
	}
	if q.Product != "" && !slices.Contains(entProducts, q.Product) {
		return q, apperror.Validation([]apperror.FieldError{{Field: "product", Message: "harus admin, learning, atau exam"}})
	}
	p := pagination.FromQuery(c)
	q.Page, q.Limit = p.Page, p.Limit
	return q, nil
}

func platformOnly(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	if !actor.IsPlatform() {
		return apperror.Forbidden("Hanya pengguna platform")
	}
	return nil
}

// ---- instruksi pembayaran ----

// PaymentInstructions godoc
//
//	@Summary		Instruksi pembayaran
//	@Description	Rekening tujuan transfer manual dan kontak konfirmasi pembayaran (diatur pengelola platform). Izin: billing.view.
//	@Tags			Langganan & Tagihan
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.SuccessBody{data=PaymentInstructionsResponse}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/billing/payment-instructions [get]
func (h *Handler) PaymentInstructions(c *fiber.Ctx) error {
	res, err := h.service.PaymentInstructions(c.UserContext())
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// PlatformPaymentInstructions godoc
//
//	@Summary		Lihat pengaturan pembayaran
//	@Description	Instruksi pembayaran manual beserta pengubah terakhir. Hanya pengguna platform; ditolak selama impersonasi. Izin: platform_payment_settings.view.
//	@Tags			Platform: Penagihan
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.SuccessBody{data=PaymentInstructionsResponse}
//	@Failure		401	{object}	response.ErrorBody
//	@Failure		403	{object}	response.ErrorBody
//	@Failure		404	{object}	response.ErrorBody
//	@Router			/platform/payment-instructions [get]
func (h *Handler) PlatformPaymentInstructions(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	res, err := h.service.PlatformPaymentInstructions(c.UserContext(), actor)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// UpdatePaymentInstructions godoc
//
//	@Summary		Ubah pengaturan pembayaran
//	@Description	Mengganti rekening tujuan transfer dan kontak konfirmasi (WhatsApp/telepon 8–15 digit, email opsional). Berlaku langsung untuk halaman tagihan dan PDF invoice belum lunas; tercatat di audit log (payment_instructions.update). Hanya pengguna platform; ditolak selama impersonasi. Izin: platform_payment_settings.update.
//	@Tags			Platform: Penagihan
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		PaymentInstructionsRequest	true	"Instruksi pembayaran"
//	@Success		200		{object}	response.SuccessBody{data=PaymentInstructionsResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		404		{object}	response.ErrorBody
//	@Router			/platform/payment-instructions [put]
func (h *Handler) UpdatePaymentInstructions(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	var req PaymentInstructionsRequest
	if err := h.validate.BindBody(c, &req); err != nil {
		return err
	}
	res, err := h.service.UpdatePaymentInstructions(c.UserContext(), actor, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Pengaturan pembayaran berhasil diperbarui", res)
}
