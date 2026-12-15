package billing

import (
	"context"
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"gorm.io/gorm/clause"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// Instruksi pembayaran manual (transfer bank) disimpan di database, satu baris (id = 1). Sekolah
// membacanya di halaman tagihan dan di PDF invoice belum lunas; super admin mengubahnya di Konsol
// Platform (Pengaturan Pembayaran).

const (
	paymentInstructionsID     = 1
	auditPaymentInstructions  = "payment_instructions.update"
	entityPaymentInstructions = "payment_instructions"
)

var (
	accountNumberPattern = regexp.MustCompile(`^[0-9][0-9 .-]*[0-9]$`)
	contactPattern       = regexp.MustCompile(`^\+?[0-9][0-9 ().-]*[0-9]$`)
)

// PaymentInstructions adalah baris tunggal tabel payment_instructions.
type PaymentInstructions struct {
	ID                  int16      `gorm:"primaryKey"`
	BankName            string     `gorm:"column:bank_name"`
	AccountNumber       string     `gorm:"column:account_number"`
	AccountHolder       string     `gorm:"column:account_holder"`
	ConfirmationContact string     `gorm:"column:confirmation_contact"`
	ConfirmationEmail   *string    `gorm:"column:confirmation_email"`
	Notes               *string    `gorm:"column:notes"`
	UpdatedBy           *uuid.UUID `gorm:"column:updated_by"`
	UpdatedAt           time.Time  `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (PaymentInstructions) TableName() string { return "payment_instructions" }

// ---- repository ----

func (r *gormRepository) PaymentInstructions(ctx context.Context) (*PaymentInstructions, error) {
	return first[PaymentInstructions](r.conn(ctx).Where("id = ?", paymentInstructionsID))
}

func (r *gormRepository) LockPaymentInstructions(ctx context.Context) (*PaymentInstructions, error) {
	return first[PaymentInstructions](r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", paymentInstructionsID))
}

func (r *gormRepository) UpdatePaymentInstructions(ctx context.Context, p *PaymentInstructions) error {
	res := r.conn(ctx).Model(&PaymentInstructions{}).Where("id = ?", paymentInstructionsID).Updates(map[string]any{
		"bank_name": p.BankName, "account_number": p.AccountNumber, "account_holder": p.AccountHolder,
		"confirmation_contact": p.ConfirmationContact, "confirmation_email": p.ConfirmationEmail,
		"notes": p.Notes, "updated_by": p.UpdatedBy,
	})
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- service ----

// PaymentInstructions mengembalikan instruksi pembayaran untuk sekolah (tanpa updated_by).
func (s *Service) PaymentInstructions(ctx context.Context) (*PaymentInstructionsResponse, error) {
	p, err := s.repo.PaymentInstructions(ctx)
	if err != nil {
		return nil, instructionsError(err)
	}
	res := toInstructionsResponse(p)
	res.UpdatedBy = nil
	return &res, nil
}

// PlatformPaymentInstructions mengembalikan instruksi pembayaran untuk pengguna platform.
func (s *Service) PlatformPaymentInstructions(ctx context.Context, actor identity.Identity) (*PaymentInstructionsResponse, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	p, err := s.repo.PaymentInstructions(ctx)
	if err != nil {
		return nil, instructionsError(err)
	}
	res := toInstructionsResponse(p)
	return &res, nil
}

// UpdatePaymentInstructions mengganti instruksi pembayaran; audit dicatat di transaksi yang sama.
func (s *Service) UpdatePaymentInstructions(ctx context.Context, actor identity.Identity,
	req PaymentInstructionsRequest) (*PaymentInstructionsResponse, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	next, err := normalizeInstructions(req)
	if err != nil {
		return nil, err
	}
	actorID := actor.UserID
	next.UpdatedBy = &actorID
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		cur, err := s.repo.LockPaymentInstructions(ctx)
		if err != nil {
			return err
		}
		if err := s.repo.UpdatePaymentInstructions(ctx, next); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{Action: auditPaymentInstructions, EntityType: entityPaymentInstructions,
			EntityID: "1", Changes: audit.Diff(instructionsSnapshot(cur), instructionsSnapshot(next))})
	})
	if err != nil {
		return nil, instructionsError(err)
	}
	return s.PlatformPaymentInstructions(ctx, actor)
}

// normalizeInstructions merapikan (trim, email huruf kecil, teks kosong → null) dan memvalidasi isian.
func normalizeInstructions(req PaymentInstructionsRequest) (*PaymentInstructions, error) {
	var fields []apperror.FieldError
	bad := func(field, msg string) { fields = append(fields, apperror.FieldError{Field: field, Message: msg}) }

	p := &PaymentInstructions{
		ID:                  paymentInstructionsID,
		BankName:            strings.TrimSpace(req.BankName),
		AccountNumber:       strings.TrimSpace(req.AccountNumber),
		AccountHolder:       strings.TrimSpace(req.AccountHolder),
		ConfirmationContact: strings.TrimSpace(req.ConfirmationContact),
		ConfirmationEmail:   optionalText(req.ConfirmationEmail),
		Notes:               optionalText(req.Notes),
	}
	if n := len([]rune(p.BankName)); n < 2 || n > 100 {
		bad("bank_name", "wajib diisi, 2–100 karakter")
	}
	if n := countDigits(p.AccountNumber); !accountNumberPattern.MatchString(p.AccountNumber) || n < 5 || len(p.AccountNumber) > 50 {
		bad("account_number", "hanya angka (boleh spasi, titik, atau minus), minimal 5 digit")
	}
	if n := len([]rune(p.AccountHolder)); n < 2 || n > 150 {
		bad("account_holder", "wajib diisi, 2–150 karakter")
	}
	if n := countDigits(p.ConfirmationContact); !contactPattern.MatchString(p.ConfirmationContact) || n < 8 || n > 15 ||
		len(p.ConfirmationContact) > 50 {
		bad("confirmation_contact", "nomor WhatsApp/telepon tidak valid (8–15 digit, boleh diawali +)")
	}
	if p.ConfirmationEmail != nil {
		email := strings.ToLower(*p.ConfirmationEmail)
		p.ConfirmationEmail = &email
		if a, err := mail.ParseAddress(email); err != nil || a.Address != email || len(email) > 150 {
			bad("confirmation_email", "format email tidak valid")
		}
	}
	if p.Notes != nil && len([]rune(*p.Notes)) > 2000 {
		bad("notes", "maksimal 2000 karakter")
	}
	if len(fields) > 0 {
		return nil, apperror.Validation(fields)
	}
	return p, nil
}

func optionalText(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

func countDigits(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

func instructionsSnapshot(p *PaymentInstructions) map[string]any {
	return map[string]any{"bank_name": p.BankName, "account_number": p.AccountNumber, "account_holder": p.AccountHolder,
		"confirmation_contact": p.ConfirmationContact, "confirmation_email": p.ConfirmationEmail, "notes": p.Notes}
}

func toInstructionsResponse(p *PaymentInstructions) PaymentInstructionsResponse {
	return PaymentInstructionsResponse{BankName: p.BankName, AccountNumber: p.AccountNumber, AccountHolder: p.AccountHolder,
		ConfirmationContact: p.ConfirmationContact, ConfirmationEmail: p.ConfirmationEmail, Notes: p.Notes,
		UpdatedBy: p.UpdatedBy, UpdatedAt: p.UpdatedAt}
}

func instructionsError(err error) error {
	if errors.Is(err, ErrNotFound) {
		return apperror.NotFound("Instruksi pembayaran belum diatur")
	}
	return mapError(err)
}

// invoiceInstructions mengambil instruksi untuk PDF invoice belum lunas; nil bila belum ada.
func (s *Service) invoiceInstructions(ctx context.Context, row *InvoiceRow) (*PaymentInstructions, error) {
	if row.Status != InvoiceUnpaid {
		return nil, nil
	}
	p, err := s.repo.PaymentInstructions(ctx)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return p, err
}
