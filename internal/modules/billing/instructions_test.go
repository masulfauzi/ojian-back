package billing

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
)

func strp(s string) *string { return &s }

func validInstructions() PaymentInstructionsRequest {
	return PaymentInstructionsRequest{BankName: " BANK BRI ", AccountNumber: "0123-01-000123-30-1",
		AccountHolder: "PT Mulang Indonesia", ConfirmationContact: "+62 812-3456-7890",
		ConfirmationEmail: strp(" Tagihan@Mulang.ID "), Notes: strp("  ")}
}

func TestPaymentInstructionsNormalize(t *testing.T) {
	p, err := normalizeInstructions(validInstructions())
	require.NoError(t, err)
	assert.Equal(t, "BANK BRI", p.BankName)
	require.NotNil(t, p.ConfirmationEmail)
	assert.Equal(t, "tagihan@mulang.id", *p.ConfirmationEmail)
	assert.Nil(t, p.Notes, "catatan kosong menjadi null")

	req := validInstructions()
	req.ConfirmationEmail = nil
	_, err = normalizeInstructions(req)
	assert.NoError(t, err, "email opsional")
}

func TestPaymentInstructionsValidation(t *testing.T) {
	cases := map[string]func(r *PaymentInstructionsRequest){
		"bank_name":            func(r *PaymentInstructionsRequest) { r.BankName = " " },
		"account_number":       func(r *PaymentInstructionsRequest) { r.AccountNumber = "12AB345" },
		"account_holder":       func(r *PaymentInstructionsRequest) { r.AccountHolder = "x" },
		"confirmation_contact": func(r *PaymentInstructionsRequest) { r.ConfirmationContact = "08xx-xxxx-xxxx" },
		"confirmation_email":   func(r *PaymentInstructionsRequest) { r.ConfirmationEmail = strp("bukan-email") },
		"notes":                func(r *PaymentInstructionsRequest) { r.Notes = strp(strings.Repeat("a", 2001)) },
	}
	for field, mutate := range cases {
		req := validInstructions()
		mutate(&req)
		_, err := normalizeInstructions(req)
		var ae *apperror.Error
		require.ErrorAs(t, err, &ae, field)
		assert.Equal(t, apperror.CodeValidation, ae.Code, field)
		require.Len(t, ae.Fields, 1, field)
		assert.Equal(t, field, ae.Fields[0].Field)
	}
	req := validInstructions()
	req.AccountNumber = "1234"
	_, err := normalizeInstructions(req)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "minimal 5 digit")
	req = validInstructions()
	req.ConfirmationContact = "0812345"
	_, err = normalizeInstructions(req)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "minimal 8 digit")
}

func TestPDFRendersPaymentInstructions(t *testing.T) {
	items, _ := json.Marshal([]Item{{Description: "Ujian per peserta", Quantity: 10, UnitPrice: 2000, Amount: 20000}})
	row := &InvoiceRow{Invoice: Invoice{Number: "INV/2026/12/0002", Kind: KindExamEvent, Quantity: 10, UnitPrice: 2000,
		Amount: 20000, Status: InvoiceUnpaid, IssuedAt: ts("2026-12-01T01:00:00Z"), DueAt: ts("2026-12-15T01:00:00Z"),
		Items: database.JSON(items)}, SchoolName: "SMP Contoh", Timezone: "Asia/Jakarta"}
	p, err := normalizeInstructions(validInstructions())
	require.NoError(t, err)
	p.Notes = strp("Placeholder — ubah di Konsol Platform")
	with, err := RenderInvoicePDF(row, p)
	require.NoError(t, err)
	assert.Equal(t, "%PDF", string(with[:4]))
	without, err := RenderInvoicePDF(row, nil)
	require.NoError(t, err)
	assert.Equal(t, "%PDF", string(without[:4]))
}
