package billing

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var (
	ErrNotFound  = errors.New("data penagihan tidak ditemukan")
	ErrDuplicate = errors.New("data penagihan duplikat")
	ErrInUse     = errors.New("data penagihan masih dipakai")
	ErrInvalid   = errors.New("data penagihan tidak konsisten")
)

// GuardError membawa pesan trigger penjaga invoice (BL001).
type GuardError struct{ Message string }

func (e *GuardError) Error() string { return e.Message }

type EntitlementFilter struct {
	SchoolID *uuid.UUID
	Product  string
	Status   string
	Offset   int
	Limit    int
}

type InvoiceFilter struct {
	SchoolID *uuid.UUID
	Status   string
	Kind     string
	// ExamEventID: invoice awal dan peserta tambahan milik satu event ujian.
	ExamEventID *uuid.UUID
	Search      string
	From        *time.Time
	To          *time.Time
	Offset      int
	Limit       int
}

// EntitlementRow adalah entitlement beserta nama sekolah, paket, dan semester.
type EntitlementRow struct {
	Entitlement
	SchoolName       string
	PlanName         *string
	SemesterTerm     *int16
	AcademicYearName *string
	Timezone         string
}

// Repository adalah satu-satunya pemakai GORM untuk tabel plans, entitlements, invoices, dan
// invoice_sequences. Tabel lain (sekolah, semester, siswa) hanya dibaca.
type Repository interface {
	ListPlans(ctx context.Context) ([]Plan, error)
	FindPlan(ctx context.Context, id uuid.UUID) (*Plan, error)
	ActivePlan(ctx context.Context, product string) (*Plan, error)
	CreatePlan(ctx context.Context, p *Plan) error
	UpdatePlan(ctx context.Context, p *Plan) error
	DeletePlan(ctx context.Context, id uuid.UUID) error

	EntitlementsFor(ctx context.Context, schoolID uuid.UUID, product string) ([]Entitlement, error)
	ListEntitlements(ctx context.Context, f EntitlementFilter) ([]EntitlementRow, int64, error)
	FindEntitlement(ctx context.Context, id uuid.UUID) (*EntitlementRow, error)
	LockEntitlement(ctx context.Context, id uuid.UUID) (*Entitlement, error)
	CreateEntitlement(ctx context.Context, e *Entitlement) error
	UpdateEntitlement(ctx context.Context, id uuid.UUID, fields map[string]any) error
	// PendingSubscription mencari langganan menunggu bayar untuk semester tertentu.
	PendingSubscription(ctx context.Context, schoolID uuid.UUID, product string, semesterID uuid.UUID) (*Entitlement, error)
	// LockExamTrial mengunci jatah trial ujian yang belum dipakai; nil bila tidak ada.
	LockExamTrial(ctx context.Context, schoolID uuid.UUID) (*Entitlement, error)
	HasExamTrial(ctx context.Context, schoolID uuid.UUID) (bool, error)
	// ExpireEntitlements menandai expired entitlement aktif yang valid_until-nya sudah lewat.
	ExpireEntitlements(ctx context.Context, now time.Time) (int, error)

	NextSeq(ctx context.Context, period string) (int, error)
	CreateInvoice(ctx context.Context, inv *Invoice) error
	FindInvoice(ctx context.Context, id uuid.UUID) (*InvoiceRow, error)
	LockInvoice(ctx context.Context, id uuid.UUID) (*Invoice, error)
	UpdateInvoice(ctx context.Context, id uuid.UUID, fields map[string]any) error
	ListInvoices(ctx context.Context, f InvoiceFilter) ([]InvoiceRow, int64, error)
	// VoidUnpaid membatalkan invoice belum lunas dengan ref_id dan jenis tertentu.
	VoidUnpaid(ctx context.Context, refID uuid.UUID, kinds []string, reason string, now time.Time) (int, error)
	// AddonOverlap: ada invoice tambahan belum lunas untuk event ini yang memuat salah satu siswa.
	AddonOverlap(ctx context.Context, eventID uuid.UUID, studentIDs []uuid.UUID) (bool, error)

	Semester(ctx context.Context, schoolID, semesterID uuid.UUID) (*SemesterRef, error)
	// ActiveSemester mengembalikan semester aktif sekolah; nil bila tidak ada.
	ActiveSemester(ctx context.Context, schoolID uuid.UUID) (*SemesterRef, error)
	SchoolExists(ctx context.Context, schoolID uuid.UUID) (bool, error)
	ActiveStudentCount(ctx context.Context, schoolID uuid.UUID) (int, error)

	// Instruksi pembayaran manual (baris tunggal payment_instructions).
	PaymentInstructions(ctx context.Context) (*PaymentInstructions, error)
	LockPaymentInstructions(ctx context.Context) (*PaymentInstructions, error)
	UpdatePaymentInstructions(ctx context.Context, p *PaymentInstructions) error
}

type gormRepository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepository{db: db} }

func (r *gormRepository) conn(ctx context.Context) *gorm.DB { return database.Conn(ctx, r.db) }

// ---- plans ----

func (r *gormRepository) ListPlans(ctx context.Context) ([]Plan, error) {
	rows := []Plan{}
	err := r.conn(ctx).Order("product, is_active DESC, code").Find(&rows).Error
	return rows, err
}

func (r *gormRepository) FindPlan(ctx context.Context, id uuid.UUID) (*Plan, error) {
	return first[Plan](r.conn(ctx).Where("id = ?", id))
}

func (r *gormRepository) ActivePlan(ctx context.Context, product string) (*Plan, error) {
	return first[Plan](r.conn(ctx).Where("product = ? AND is_active", product))
}

func (r *gormRepository) CreatePlan(ctx context.Context, p *Plan) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	return translate(r.conn(ctx).Create(p).Error)
}

func (r *gormRepository) UpdatePlan(ctx context.Context, p *Plan) error {
	res := r.conn(ctx).Model(p).
		Select("code", "name", "description", "price", "limits", "is_active").Updates(p)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) DeletePlan(ctx context.Context, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ?", id).Delete(&Plan{})
	if errors.Is(res.Error, gorm.ErrForeignKeyViolated) {
		return ErrInUse
	}
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- entitlements ----

func (r *gormRepository) EntitlementsFor(ctx context.Context, schoolID uuid.UUID, product string) ([]Entitlement, error) {
	rows := []Entitlement{}
	err := r.conn(ctx).Where("school_id = ? AND product = ? AND status IN ?", schoolID, product,
		[]string{StatusActive, StatusExpired}).Order("valid_from").Find(&rows).Error
	return rows, err
}

const entSelect = `e.*, sc.name AS school_name, sc.timezone, p.name AS plan_name, sm.term AS semester_term,
	ay.name AS academic_year_name`

func (r *gormRepository) entBase(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Table("entitlements e").
		Joins("JOIN schools sc ON sc.id = e.school_id").
		Joins("LEFT JOIN plans p ON p.id = e.plan_id").
		Joins("LEFT JOIN semesters sm ON sm.id = e.semester_id").
		Joins("LEFT JOIN academic_years ay ON ay.id = sm.academic_year_id")
}

func (r *gormRepository) ListEntitlements(ctx context.Context, f EntitlementFilter) ([]EntitlementRow, int64, error) {
	q := r.entBase(ctx)
	if f.SchoolID != nil {
		q = q.Where("e.school_id = ?", *f.SchoolID)
	}
	if f.Product != "" {
		q = q.Where("e.product = ?", f.Product)
	}
	if f.Status != "" {
		q = q.Where("e.status = ?", f.Status)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []EntitlementRow{}
	if total == 0 {
		return rows, 0, nil
	}
	err := q.Select(entSelect).Order("e.valid_from DESC, e.created_at DESC").Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) FindEntitlement(ctx context.Context, id uuid.UUID) (*EntitlementRow, error) {
	var row EntitlementRow
	res := r.entBase(ctx).Where("e.id = ?", id).Select(entSelect).Limit(1).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *gormRepository) LockEntitlement(ctx context.Context, id uuid.UUID) (*Entitlement, error) {
	return first[Entitlement](r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id))
}

func (r *gormRepository) CreateEntitlement(ctx context.Context, e *Entitlement) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	return translate(r.conn(ctx).Create(e).Error)
}

func (r *gormRepository) UpdateEntitlement(ctx context.Context, id uuid.UUID, fields map[string]any) error {
	res := r.conn(ctx).Model(&Entitlement{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) PendingSubscription(ctx context.Context, schoolID uuid.UUID, product string, semesterID uuid.UUID) (*Entitlement, error) {
	e, err := first[Entitlement](r.conn(ctx).Where("school_id = ? AND product = ? AND semester_id = ? AND status = ?",
		schoolID, product, semesterID, StatusPending))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return e, err
}

func (r *gormRepository) LockExamTrial(ctx context.Context, schoolID uuid.UUID) (*Entitlement, error) {
	e, err := first[Entitlement](r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("school_id = ? AND product = 'exam' AND source = ? AND status = ?", schoolID, SourceTrial, StatusActive))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return e, err
}

func (r *gormRepository) HasExamTrial(ctx context.Context, schoolID uuid.UUID) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&Entitlement{}).
		Where("school_id = ? AND product = 'exam' AND source = ? AND status = ?", schoolID, SourceTrial, StatusActive).
		Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) ExpireEntitlements(ctx context.Context, now time.Time) (int, error) {
	res := r.conn(ctx).Model(&Entitlement{}).
		Where("status = ? AND valid_until IS NOT NULL AND valid_until <= ?", StatusActive, now).
		Update("status", StatusExpired)
	return int(res.RowsAffected), res.Error
}

// ---- invoices ----

func (r *gormRepository) NextSeq(ctx context.Context, period string) (int, error) {
	var n int
	err := r.conn(ctx).Raw(`
		INSERT INTO invoice_sequences (period, last_no) VALUES (?, 1)
		ON CONFLICT (period) DO UPDATE SET last_no = invoice_sequences.last_no + 1
		RETURNING last_no`, period).Scan(&n).Error
	return n, err
}

func (r *gormRepository) CreateInvoice(ctx context.Context, inv *Invoice) error {
	if inv.ID == uuid.Nil {
		inv.ID = uuid.New()
	}
	return translate(r.conn(ctx).Create(inv).Error)
}

const invSelect = `i.*, sc.name AS school_name, sc.code AS school_code, sc.address AS school_address,
	sc.city AS school_city, sc.timezone`

func (r *gormRepository) invBase(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Table("invoices i").Joins("JOIN schools sc ON sc.id = i.school_id")
}

func (r *gormRepository) FindInvoice(ctx context.Context, id uuid.UUID) (*InvoiceRow, error) {
	var row InvoiceRow
	res := r.invBase(ctx).Where("i.id = ?", id).Select(invSelect).Limit(1).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *gormRepository) LockInvoice(ctx context.Context, id uuid.UUID) (*Invoice, error) {
	return first[Invoice](r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id))
}

func (r *gormRepository) UpdateInvoice(ctx context.Context, id uuid.UUID, fields map[string]any) error {
	res := r.conn(ctx).Model(&Invoice{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) ListInvoices(ctx context.Context, f InvoiceFilter) ([]InvoiceRow, int64, error) {
	q := r.invBase(ctx)
	if f.SchoolID != nil {
		q = q.Where("i.school_id = ?", *f.SchoolID)
	}
	if f.Status != "" {
		q = q.Where("i.status = ?", f.Status)
	}
	if f.Kind != "" {
		q = q.Where("i.kind = ?", f.Kind)
	}
	if f.ExamEventID != nil {
		q = q.Where("i.ref_id = ? AND i.kind IN ?", *f.ExamEventID, []string{KindExamEvent, KindExamAddon})
	}
	if f.Search != "" {
		p := pagination.ContainsPattern(f.Search)
		q = q.Where("(i.number ILIKE ? OR sc.name ILIKE ?)", p, p)
	}
	if f.From != nil {
		q = q.Where("i.issued_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("i.issued_at < ?", *f.To)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []InvoiceRow{}
	if total == 0 {
		return rows, 0, nil
	}
	err := q.Select(invSelect).Order("i.issued_at DESC, i.number DESC").Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) VoidUnpaid(ctx context.Context, refID uuid.UUID, kinds []string, reason string, now time.Time) (int, error) {
	res := r.conn(ctx).Model(&Invoice{}).
		Where("ref_id = ? AND kind IN ? AND status = ?", refID, kinds, InvoiceUnpaid).
		Updates(map[string]any{"status": InvoiceVoid, "voided_at": now, "void_reason": reason})
	return int(res.RowsAffected), translate(res.Error)
}

func (r *gormRepository) AddonOverlap(ctx context.Context, eventID uuid.UUID, studentIDs []uuid.UUID) (bool, error) {
	if len(studentIDs) == 0 {
		return false, nil
	}
	ids := make([]string, len(studentIDs))
	for i, id := range studentIDs {
		ids[i] = id.String()
	}
	var found bool
	err := r.conn(ctx).Raw(`
		SELECT EXISTS (
			SELECT 1 FROM invoices i, jsonb_array_elements(i.items) it
			WHERE i.ref_id = ? AND i.kind = ? AND i.status = ? AND it->>'student_id' IN ?)`,
		eventID, KindExamAddon, InvoiceUnpaid, ids).Scan(&found).Error
	return found, err
}

// ---- data sekolah (baca saja) ----

const semesterSelect = `SELECT sm.id, sm.term, ay.name AS academic_year_name, sm.start_date, sm.end_date, sc.timezone
	FROM semesters sm
	JOIN academic_years ay ON ay.id = sm.academic_year_id
	JOIN schools sc ON sc.id = sm.school_id `

func (r *gormRepository) Semester(ctx context.Context, schoolID, semesterID uuid.UUID) (*SemesterRef, error) {
	var s SemesterRef
	res := r.conn(ctx).Raw(semesterSelect+"WHERE sm.school_id = ? AND sm.id = ?", schoolID, semesterID).Scan(&s)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &s, nil
}

func (r *gormRepository) ActiveSemester(ctx context.Context, schoolID uuid.UUID) (*SemesterRef, error) {
	var s SemesterRef
	res := r.conn(ctx).Raw(semesterSelect+"WHERE sm.school_id = ? AND sm.is_active", schoolID).Scan(&s)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &s, nil
}

func (r *gormRepository) SchoolExists(ctx context.Context, schoolID uuid.UUID) (bool, error) {
	var n int64
	err := r.conn(ctx).Table("schools").Where("id = ? AND deleted_at IS NULL", schoolID).Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) ActiveStudentCount(ctx context.Context, schoolID uuid.UUID) (int, error) {
	var n int64
	err := r.conn(ctx).Table("students").
		Where("school_id = ? AND status = 'active' AND deleted_at IS NULL", schoolID).Count(&n).Error
	return int(n), err
}

// ---- helper ----

func first[T any](q *gorm.DB) (*T, error) {
	var v T
	res := q.Limit(1).Find(&v)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &v, nil
}

// translate memetakan error database ke sentinel error modul.
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return ErrDuplicate
	case errors.Is(err, gorm.ErrForeignKeyViolated), errors.Is(err, gorm.ErrCheckConstraintViolated):
		return ErrInvalid
	}
	if msg, ok := database.BillingGuardMessage(err); ok {
		return &GuardError{Message: msg}
	}
	return err
}
