package billing

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// Kode menu yang menjadi dasar hak akses endpoint modul ini.
const (
	menuBilling      = "billing"
	menuPlans        = "platform_plans"
	menuInvoices     = "platform_invoices"
	menuEntitlements = "platform_entitlements"
	menuPaymentSet   = "platform_payment_settings"
)

func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(menu string, a middleware.Action) fiber.Handler { return m.guard.Can(menu, a) }

	// Sekolah: menu Langganan & Tagihan (produk core, selalu terbuka).
	b := router.Group("/billing", m.guard.Authenticated())
	b.Get("/products", can(menuBilling, middleware.ActionView), m.handler.Products)
	b.Get("/entitlements", can(menuBilling, middleware.ActionView), m.handler.Entitlements)
	b.Post("/subscriptions", can(menuBilling, middleware.ActionCreate), m.handler.RequestSubscription)
	b.Get("/invoices", can(menuBilling, middleware.ActionView), m.handler.Invoices)
	anyView := m.guard.CanAny(middleware.ActionView, menuBilling, menuInvoices)
	b.Get("/invoices/:id", anyView, m.handler.Invoice)
	b.Get("/invoices/:id/pdf", anyView, m.handler.InvoicePDF)
	b.Get("/payment-instructions", can(menuBilling, middleware.ActionView), m.handler.PaymentInstructions)

	// Platform: paket, invoice, dan langganan semua sekolah. Service juga mewajibkan pengguna platform.
	p := router.Group("/platform", m.guard.Authenticated())
	p.Get("/plans", can(menuPlans, middleware.ActionView), m.handler.ListPlans)
	p.Post("/plans", can(menuPlans, middleware.ActionCreate), m.handler.CreatePlan)
	p.Get("/plans/:id", can(menuPlans, middleware.ActionView), m.handler.GetPlan)
	p.Put("/plans/:id", can(menuPlans, middleware.ActionUpdate), m.handler.UpdatePlan)
	p.Delete("/plans/:id", can(menuPlans, middleware.ActionDelete), m.handler.DeletePlan)

	p.Get("/invoices", can(menuInvoices, middleware.ActionView), m.handler.PlatformInvoices)
	p.Post("/invoices/:id/mark-paid", can(menuInvoices, middleware.ActionUpdate), m.handler.MarkPaid)
	p.Post("/invoices/:id/void", can(menuInvoices, middleware.ActionUpdate), m.handler.Void)

	p.Get("/entitlements", can(menuEntitlements, middleware.ActionView), m.handler.PlatformEntitlements)
	p.Post("/entitlements", can(menuEntitlements, middleware.ActionCreate), m.handler.Grant)
	p.Post("/entitlements/:id/cancel", can(menuEntitlements, middleware.ActionUpdate), m.handler.CancelEntitlement)

	p.Get("/payment-instructions", can(menuPaymentSet, middleware.ActionView), m.handler.PlatformPaymentInstructions)
	p.Put("/payment-instructions", can(menuPaymentSet, middleware.ActionUpdate), m.handler.UpdatePaymentInstructions)
}
