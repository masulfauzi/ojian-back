package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// Invoice PDF memakai github.com/go-pdf/fpdf: pure Go tanpa dependensi lain (tidak perlu Chrome/
// wkhtmltopdf/Gotenberg), lisensi MIT, dan merupakan penerus gofpdf yang masih dirawat. Font inti
// (Helvetica) dengan penerjemah cp1252 cukup untuk teks Indonesia.

// SellerName tampil di kop invoice.
const SellerName = "Mulang.id"

// InvoicePDF membuat PDF invoice; pengguna sekolah hanya invoice sekolahnya.
func (s *Service) InvoicePDF(ctx context.Context, actor identity.Identity, id uuid.UUID) ([]byte, string, error) {
	row, err := s.findInvoice(ctx, actor, id)
	if err != nil {
		return nil, "", err
	}
	instr, err := s.invoiceInstructions(ctx, row)
	if err != nil {
		return nil, "", apperror.Internal(err)
	}
	data, err := RenderInvoicePDF(row, instr)
	if err != nil {
		return nil, "", apperror.Internal(err)
	}
	return data, strings.ReplaceAll(row.Number, "/", "-") + ".pdf", nil
}

// RenderInvoicePDF menggambar invoice A4. instr (boleh nil) dicetak di bagian "Cara Pembayaran" untuk
// invoice belum lunas.
func RenderInvoicePDF(row *InvoiceRow, instr *PaymentInstructions) ([]byte, error) {
	loc := location(row.Timezone)
	var items []Item
	if err := json.Unmarshal(row.Items, &items); err != nil {
		return nil, err
	}

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetTitle(row.Number, true)
	pdf.SetAuthor(SellerName, true)
	pdf.SetMargins(15, 15, 15)
	pdf.SetAutoPageBreak(true, 20)
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.AddPage()

	// Kop.
	pdf.SetFont("Helvetica", "B", 18)
	pdf.CellFormat(100, 9, SellerName, "", 0, "L", false, 0, "")
	pdf.SetFont("Helvetica", "B", 16)
	title := "INVOICE"
	if row.Status == InvoicePaid {
		title = "INVOICE - LUNAS"
	} else if row.Status == InvoiceVoid {
		title = "INVOICE - BATAL"
	}
	pdf.CellFormat(80, 9, title, "", 1, "R", false, 0, "")
	pdf.SetFont("Helvetica", "", 10)
	pdf.CellFormat(100, 5, tr("Platform sekolah: ujian, pembelajaran, administrasi"), "", 0, "L", false, 0, "")
	pdf.CellFormat(80, 5, tr(row.Number), "", 1, "R", false, 0, "")
	pdf.Ln(6)

	// Tagihan kepada + rincian invoice.
	y := pdf.GetY()
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(100, 5, "Ditagihkan kepada:", "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 10)
	pdf.MultiCell(95, 5, tr(row.SchoolName), "", "L", false)
	if row.SchoolAddress != nil && *row.SchoolAddress != "" {
		pdf.MultiCell(95, 5, tr(*row.SchoolAddress), "", "L", false)
	}
	if row.SchoolCity != nil && *row.SchoolCity != "" {
		pdf.MultiCell(95, 5, tr(*row.SchoolCity), "", "L", false)
	}
	leftEnd := pdf.GetY()

	pdf.SetXY(115, y)
	meta := [][2]string{
		{"Tanggal terbit", formatDate(row.IssuedAt.In(loc))},
		{"Jatuh tempo", formatDate(row.DueAt.In(loc))},
		{"Jenis", kindLabel(row.Kind)},
		{"Status", statusLabel(row.Status)},
	}
	if row.PaidAt != nil {
		meta = append(meta, [2]string{"Dibayar", formatDate(row.PaidAt.In(loc))})
	}
	if row.ProviderRef != nil {
		meta = append(meta, [2]string{"Ref. pembayaran", *row.ProviderRef})
	}
	for _, m := range meta {
		pdf.SetX(115)
		pdf.SetFont("Helvetica", "", 10)
		pdf.CellFormat(32, 5, tr(m[0]), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "B", 10)
		pdf.CellFormat(48, 5, tr(m[1]), "", 1, "R", false, 0, "")
	}
	if pdf.GetY() < leftEnd {
		pdf.SetY(leftEnd)
	}
	pdf.Ln(8)

	// Tabel rincian.
	widths := []float64{10, 90, 20, 30, 30}
	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetFillColor(235, 238, 242)
	for i, h := range []string{"No", "Uraian", "Jumlah", "Harga", "Subtotal"} {
		align := "L"
		if i >= 2 {
			align = "R"
		}
		pdf.CellFormat(widths[i], 7, h, "1", 0, align, true, 0, "")
	}
	pdf.Ln(-1)
	pdf.SetFont("Helvetica", "", 9)
	for i, it := range items {
		lines := pdf.SplitLines([]byte(tr(it.Description)), widths[1]-2)
		h := float64(len(lines)) * 5
		if h < 6 {
			h = 6
		}
		if pdf.GetY()+h > 277 {
			pdf.AddPage()
		}
		x, yy := pdf.GetXY()
		pdf.CellFormat(widths[0], h, fmt.Sprint(i+1), "1", 0, "L", false, 0, "")
		pdf.MultiCell(widths[1], h/float64(len(lines)), tr(it.Description), "1", "L", false)
		pdf.SetXY(x+widths[0]+widths[1], yy)
		pdf.CellFormat(widths[2], h, formatInt(it.Quantity), "1", 0, "R", false, 0, "")
		pdf.CellFormat(widths[3], h, Rupiah(it.UnitPrice), "1", 0, "R", false, 0, "")
		pdf.CellFormat(widths[4], h, Rupiah(it.Amount), "1", 1, "R", false, 0, "")
	}
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(widths[0]+widths[1]+widths[2]+widths[3], 8, "TOTAL", "1", 0, "R", true, 0, "")
	pdf.CellFormat(widths[4], 8, Rupiah(row.Amount), "1", 1, "R", true, 0, "")
	pdf.Ln(8)

	pdf.SetFont("Helvetica", "", 9)
	switch row.Status {
	case InvoiceUnpaid:
		writePaymentInstructions(pdf, tr, row.Number, instr)
	case InvoiceVoid:
		reason := ""
		if row.VoidReason != nil {
			reason = ": " + *row.VoidReason
		}
		pdf.MultiCell(0, 5, tr("Invoice ini dibatalkan"+reason+"."), "", "L", false)
	}
	if row.Notes != nil && *row.Notes != "" {
		pdf.Ln(2)
		pdf.MultiCell(0, 5, tr("Catatan: "+*row.Notes), "", "L", false)
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writePaymentInstructions menulis bagian "Cara Pembayaran" (rekening tujuan dan kontak konfirmasi).
func writePaymentInstructions(pdf *fpdf.Fpdf, tr func(string) string, number string, instr *PaymentInstructions) {
	pdf.SetFont("Helvetica", "B", 11)
	pdf.CellFormat(0, 6, "Cara Pembayaran", "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	if instr == nil {
		pdf.MultiCell(0, 5, tr("Pembayaran melalui transfer bank. Cantumkan nomor invoice "+number+
			" pada berita transfer dan kirim bukti transfer ke pengelola platform. Layanan aktif setelah pembayaran dikonfirmasi."), "", "L", false)
		return
	}
	pdf.MultiCell(0, 5, tr("Transfer sesuai TOTAL ke rekening berikut:"), "", "L", false)
	rows := [][2]string{
		{"Bank", instr.BankName},
		{"Nomor rekening", instr.AccountNumber},
		{"Atas nama", instr.AccountHolder},
		{"Berita transfer", number},
	}
	for _, r := range rows {
		pdf.SetFont("Helvetica", "", 9)
		pdf.CellFormat(35, 5, tr(r[0]), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "B", 9)
		pdf.MultiCell(0, 5, tr(r[1]), "", "L", false)
	}
	pdf.SetFont("Helvetica", "", 9)
	contact := "Kirim bukti transfer ke WhatsApp/telepon " + instr.ConfirmationContact
	if instr.ConfirmationEmail != nil && *instr.ConfirmationEmail != "" {
		contact += " atau email " + *instr.ConfirmationEmail
	}
	pdf.Ln(1)
	pdf.MultiCell(0, 5, tr(contact+". Layanan aktif setelah pembayaran dikonfirmasi."), "", "L", false)
	if instr.Notes != nil && *instr.Notes != "" {
		pdf.MultiCell(0, 5, tr(*instr.Notes), "", "L", false)
	}
}

// Rupiah memformat angka sebagai Rp1.234.567 (sen ditampilkan bila ada: Rp1.234,50).
func Rupiah(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	cents := int64(v*100 + 0.5)
	s := "Rp" + groupThousands(cents/100)
	if c := cents % 100; c != 0 {
		s += fmt.Sprintf(",%02d", c)
	}
	if neg {
		s = "-" + s
	}
	return s
}

func formatInt(n int) string { return groupThousands(int64(n)) }

func groupThousands(n int64) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return b.String()
}

var monthNames = [...]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus",
	"September", "Oktober", "November", "Desember"}

func formatDate(t time.Time) string {
	return fmt.Sprintf("%d %s %d", t.Day(), monthNames[t.Month()-1], t.Year())
}

func kindLabel(k string) string {
	switch k {
	case KindSubscription:
		return "Langganan semester"
	case KindExamEvent:
		return "Event ujian"
	case KindExamAddon:
		return "Peserta tambahan"
	}
	return k
}

func statusLabel(s string) string {
	switch s {
	case InvoicePaid:
		return "Lunas"
	case InvoiceVoid:
		return "Batal"
	}
	return "Belum dibayar"
}
