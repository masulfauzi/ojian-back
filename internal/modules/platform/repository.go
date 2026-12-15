package platform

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

// ErrNotFound dikembalikan bila sekolah tidak ditemukan.
var ErrNotFound = errors.New("sekolah tidak ditemukan")

// SchoolFilter adalah kriteria daftar sekolah konsol platform.
type SchoolFilter struct {
	ID        *uuid.UUID
	Search    string
	IsActive  *bool
	Product   string // punya entitlement aktif untuk produk ini
	Trial     string // active | expired | none
	HasUnpaid *bool
	Sort      string
	Now       time.Time
	Offset    int
	Limit     int
}

// SchoolRow adalah satu sekolah beserta angka ringkasnya.
type SchoolRow struct {
	ID             uuid.UUID
	Code           string
	NPSN           *string
	Name           string
	EducationLevel string
	City           *string
	Province       *string
	Timezone       string
	IsActive       bool
	CreatedAt      time.Time
	Students       int
	Teachers       int
	LastActivityAt *time.Time
	UnpaidInvoices int
	UnpaidTotal    float64
}

// EntitlementRow adalah entitlement sekolah (untuk produk aktif, status trial, dan riwayat).
type EntitlementRow struct {
	ID            uuid.UUID
	SchoolID      uuid.UUID
	SchoolName    string
	Product       string
	Source        string
	Status        string
	ValidFrom     time.Time
	ValidUntil    *time.Time
	PlanName      *string
	InvoiceNumber *string
	Notes         *string
	CreatedAt     time.Time
}

// InvoiceRow adalah invoice sekolah (detail sekolah).
type InvoiceRow struct {
	ID       uuid.UUID
	Number   string
	Kind     string
	Product  string
	Amount   float64
	Status   string
	IssuedAt time.Time
	DueAt    time.Time
	PaidAt   *time.Time
}

// EventRow adalah event ujian beserta jumlah pesertanya.
type EventRow struct {
	ID               uuid.UUID
	SchoolID         uuid.UUID
	SchoolName       string
	Name             string
	Category         string
	Status           string
	StartsOn         time.Time
	EndsOn           time.Time
	Participants     int
	PaidParticipants int
}

// Usage adalah angka pemakaian sekolah dalam satu periode.
type Usage struct {
	ActiveStudents     int
	Teachers           int
	Users              int
	EventsThisYear     int
	ParticipantsBilled int
	PaidThisYear       float64
}

// DashboardRow adalah angka ringkas dasbor platform.
type DashboardRow struct {
	SchoolsTotal     int
	SchoolsActive    int
	TrialSchools     int
	PayingAdmin      int
	PayingLearning   int
	PayingExam       int
	RevenueMonth     float64
	RevenueSemester  float64
	UnpaidCount      int
	UnpaidTotal      float64
	OverdueCount     int
	OverdueTotal     float64
	UpcomingEvents   int
	ActiveEventsNow  int
	ParticipantsNext int
}

// RevenueRow: pendapatan lunas per produk.
type RevenueRow struct {
	Product string
	Amount  float64
}

type Repository interface {
	ListSchools(ctx context.Context, f SchoolFilter) ([]SchoolRow, int64, error)
	Entitlements(ctx context.Context, schoolIDs []uuid.UUID) ([]EntitlementRow, error)
	Invoices(ctx context.Context, schoolID uuid.UUID, limit int) ([]InvoiceRow, error)
	Events(ctx context.Context, schoolID *uuid.UUID, statuses []string, from, to *time.Time, limit int) ([]EventRow, error)
	EventStatusCounts(ctx context.Context, schoolID uuid.UUID) (map[string]int, error)
	Usage(ctx context.Context, schoolID uuid.UUID, yearStart, yearEnd time.Time) (*Usage, error)
	LockSchool(ctx context.Context, id uuid.UUID) (*SchoolRow, error)
	SetSchoolActive(ctx context.Context, id uuid.UUID, active bool) error
	Dashboard(ctx context.Context, now, monthStart, semStart, horizon time.Time) (*DashboardRow, error)
	Revenue(ctx context.Context, from, to time.Time) ([]RevenueRow, error)
	Expiring(ctx context.Context, now, until time.Time, limit int) ([]EntitlementRow, error)
	ScheduleLoads(ctx context.Context, from, to time.Time) ([]ScheduleLoad, error)
}

type gormRepository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepository{db: db} }

func (r *gormRepository) conn(ctx context.Context) *gorm.DB { return database.Conn(ctx, r.db) }

// Entitlement aktif pada :now (status active dan dalam masa berlaku; jatah trial ujian tanpa akhir).
const activeEntitlement = `e.status = 'active' AND e.valid_from <= @now AND (e.valid_until IS NULL OR e.valid_until > @now)`

// notSuperseded: e bukan trial yang tertutup entitlement berbayar/manual yang sedang berlaku untuk
// produk yang sama.
const notSuperseded = `NOT (e.source = 'trial' AND EXISTS (SELECT 1 FROM entitlements p
	WHERE p.school_id = e.school_id AND p.product = e.product AND p.source <> 'trial'
	  AND p.status = 'active' AND p.valid_from <= @now AND (p.valid_until IS NULL OR p.valid_until > @now)))`

// effectiveTrial: trial administrasi/pembelajaran yang sedang menentukan status produk (padanan SQL
// dari TrialStatus active di Summarize).
const effectiveTrial = `e.source = 'trial' AND e.product <> 'exam' AND ` + activeEntitlement + ` AND ` + notSuperseded

const schoolSelect = `sc.id, sc.code, sc.npsn, sc.name, sc.education_level, sc.city, sc.province, sc.timezone,
	sc.is_active, sc.created_at,
	(SELECT count(*) FROM students st WHERE st.school_id = sc.id AND st.status = 'active' AND st.deleted_at IS NULL) AS students,
	(SELECT count(DISTINCT u.id) FROM users u
		JOIN user_roles ur ON ur.user_id = u.id
		JOIN roles ro ON ro.id = ur.role_id AND ro.code = 'teacher' AND ro.school_id IS NULL
		WHERE u.school_id = sc.id AND u.is_active AND u.deleted_at IS NULL) AS teachers,
	(SELECT max(u.last_login_at) FROM users u WHERE u.school_id = sc.id AND u.deleted_at IS NULL) AS last_activity_at,
	(SELECT count(*) FROM invoices i WHERE i.school_id = sc.id AND i.status = 'unpaid') AS unpaid_invoices,
	(SELECT coalesce(sum(i.amount), 0) FROM invoices i WHERE i.school_id = sc.id AND i.status = 'unpaid') AS unpaid_total`

var schoolSorts = map[string]string{
	"":              "sc.name, sc.id",
	"name":          "sc.name, sc.id",
	"newest":        "sc.created_at DESC, sc.id",
	"last_activity": "last_activity_at DESC NULLS LAST, sc.name",
	"unpaid":        "unpaid_total DESC, sc.name",
	"students":      "students DESC, sc.name",
}

func (r *gormRepository) ListSchools(ctx context.Context, f SchoolFilter) ([]SchoolRow, int64, error) {
	q := r.conn(ctx).Table("schools sc").Where("sc.deleted_at IS NULL")
	if f.ID != nil {
		q = q.Where("sc.id = ?", *f.ID)
	}
	if f.Search != "" {
		p := pagination.ContainsPattern(f.Search)
		q = q.Where("(sc.name ILIKE ? OR sc.code ILIKE ? OR sc.npsn ILIKE ? OR sc.city ILIKE ?)", p, p, p, p)
	}
	if f.IsActive != nil {
		q = q.Where("sc.is_active = ?", *f.IsActive)
	}
	if f.Product != "" {
		q = q.Where(`EXISTS (SELECT 1 FROM entitlements e WHERE e.school_id = sc.id AND e.product = @product AND `+
			activeEntitlement+` AND NOT (e.product = 'exam' AND e.source = 'trial'))`,
			map[string]any{"product": f.Product, "now": f.Now})
	}
	trialActive := `EXISTS (SELECT 1 FROM entitlements e WHERE e.school_id = sc.id AND ` + effectiveTrial + `)`
	trialAny := `EXISTS (SELECT 1 FROM entitlements e WHERE e.school_id = sc.id AND e.source = 'trial' AND e.product <> 'exam')`
	switch f.Trial {
	case "active":
		q = q.Where(trialActive, map[string]any{"now": f.Now})
	case "expired":
		q = q.Where(trialAny+" AND NOT "+trialActive, map[string]any{"now": f.Now})
	case "none":
		q = q.Where("NOT " + trialAny)
	}
	if f.HasUnpaid != nil {
		cond := "EXISTS (SELECT 1 FROM invoices i WHERE i.school_id = sc.id AND i.status = 'unpaid')"
		if !*f.HasUnpaid {
			cond = "NOT " + cond
		}
		q = q.Where(cond)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []SchoolRow{}
	if total == 0 {
		return rows, 0, nil
	}
	order, ok := schoolSorts[f.Sort]
	if !ok {
		order = schoolSorts[""]
	}
	q = q.Select(schoolSelect).Order(order)
	if f.Limit > 0 {
		q = q.Offset(f.Offset).Limit(f.Limit)
	}
	err := q.Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) Entitlements(ctx context.Context, schoolIDs []uuid.UUID) ([]EntitlementRow, error) {
	rows := []EntitlementRow{}
	if len(schoolIDs) == 0 {
		return rows, nil
	}
	err := r.conn(ctx).Raw(`
		SELECT e.id, e.school_id, sc.name AS school_name, e.product, e.source, e.status, e.valid_from, e.valid_until,
		       p.name AS plan_name, i.number AS invoice_number, e.notes, e.created_at
		FROM entitlements e
		JOIN schools sc ON sc.id = e.school_id
		LEFT JOIN plans p ON p.id = e.plan_id
		LEFT JOIN invoices i ON i.id = e.invoice_id
		WHERE e.school_id IN ?
		ORDER BY e.valid_from DESC, e.created_at DESC`, schoolIDs).Scan(&rows).Error
	return rows, err
}

// invoiceProduct memetakan invoice ke produk: langganan → produk entitlement, event → exam.
const invoiceProduct = `CASE WHEN i.kind = 'subscription' THEN coalesce(e.product, 'core') ELSE 'exam' END`

func (r *gormRepository) Invoices(ctx context.Context, schoolID uuid.UUID, limit int) ([]InvoiceRow, error) {
	rows := []InvoiceRow{}
	err := r.conn(ctx).Raw(`
		SELECT i.id, i.number, i.kind, `+invoiceProduct+` AS product, i.amount, i.status, i.issued_at, i.due_at, i.paid_at
		FROM invoices i
		LEFT JOIN entitlements e ON i.kind = 'subscription' AND e.id = i.ref_id
		WHERE i.school_id = ?
		ORDER BY i.issued_at DESC, i.number DESC
		LIMIT ?`, schoolID, limit).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Events(ctx context.Context, schoolID *uuid.UUID, statuses []string, from, to *time.Time, limit int) ([]EventRow, error) {
	q := r.conn(ctx).Table("exam_events ev").Joins("JOIN schools sc ON sc.id = ev.school_id").
		Where("sc.deleted_at IS NULL")
	if schoolID != nil {
		q = q.Where("ev.school_id = ?", *schoolID)
	}
	if len(statuses) > 0 {
		q = q.Where("ev.status IN ?", statuses)
	}
	if from != nil {
		q = q.Where("ev.ends_on >= ?", from.Format("2006-01-02"))
	}
	if to != nil {
		q = q.Where("ev.starts_on <= ?", to.Format("2006-01-02"))
	}
	q = q.Select(`ev.id, ev.school_id, sc.name AS school_name, ev.name, ev.category, ev.status, ev.starts_on, ev.ends_on,
		(SELECT count(*) FROM exam_event_students es WHERE es.event_id = ev.id) AS participants,
		ev.paid_participants`)
	if from != nil || to != nil {
		q = q.Order("ev.starts_on, sc.name, ev.name")
	} else {
		q = q.Order("ev.starts_on DESC, ev.name")
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	rows := []EventRow{}
	err := q.Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) EventStatusCounts(ctx context.Context, schoolID uuid.UUID) (map[string]int, error) {
	var rows []struct {
		Status string
		N      int
	}
	if err := r.conn(ctx).Raw(`SELECT status, count(*) AS n FROM exam_events WHERE school_id = ? AND NOT is_legacy
		GROUP BY status`, schoolID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, r := range rows {
		out[r.Status] = r.N
	}
	return out, nil
}

func (r *gormRepository) Usage(ctx context.Context, schoolID uuid.UUID, yearStart, yearEnd time.Time) (*Usage, error) {
	u := &Usage{}
	err := r.conn(ctx).Raw(`
		SELECT
		  (SELECT count(*) FROM students st WHERE st.school_id = @school AND st.status = 'active' AND st.deleted_at IS NULL) AS active_students,
		  (SELECT count(DISTINCT u.id) FROM users u
		     JOIN user_roles ur ON ur.user_id = u.id
		     JOIN roles ro ON ro.id = ur.role_id AND ro.code = 'teacher' AND ro.school_id IS NULL
		     WHERE u.school_id = @school AND u.is_active AND u.deleted_at IS NULL) AS teachers,
		  (SELECT count(*) FROM users u WHERE u.school_id = @school AND u.deleted_at IS NULL) AS users,
		  (SELECT count(*) FROM exam_events ev WHERE ev.school_id = @school AND NOT ev.is_legacy
		     AND ev.status <> 'cancelled' AND ev.starts_on >= @ys AND ev.starts_on < @ye) AS events_this_year,
		  (SELECT coalesce(sum(ev.paid_participants), 0) FROM exam_events ev WHERE ev.school_id = @school
		     AND NOT ev.is_legacy AND ev.status IN ('active', 'closed') AND ev.starts_on >= @ys AND ev.starts_on < @ye) AS participants_billed,
		  (SELECT coalesce(sum(i.amount), 0) FROM invoices i WHERE i.school_id = @school AND i.status = 'paid'
		     AND i.paid_at >= @yst AND i.paid_at < @yet) AS paid_this_year`,
		map[string]any{"school": schoolID, "ys": yearStart.Format("2006-01-02"), "ye": yearEnd.Format("2006-01-02"),
			"yst": yearStart, "yet": yearEnd}).Scan(u).Error
	return u, err
}

func (r *gormRepository) LockSchool(ctx context.Context, id uuid.UUID) (*SchoolRow, error) {
	var row SchoolRow
	res := r.conn(ctx).Table("schools").Select("id, code, name, is_active").
		Where("id = ? AND deleted_at IS NULL", id).Clauses(clause.Locking{Strength: "UPDATE"}).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *gormRepository) SetSchoolActive(ctx context.Context, id uuid.UUID, active bool) error {
	return r.conn(ctx).Exec(`UPDATE schools SET is_active = ? WHERE id = ? AND deleted_at IS NULL`, active, id).Error
}

func (r *gormRepository) Dashboard(ctx context.Context, now, monthStart, semStart, horizon time.Time) (*DashboardRow, error) {
	d := &DashboardRow{}
	args := map[string]any{"now": now, "ms": monthStart, "ss": semStart, "hz": horizon,
		"today": now.Format("2006-01-02"), "hzd": horizon.Format("2006-01-02")}
	err := r.conn(ctx).Raw(`
		SELECT
		  (SELECT count(*) FROM schools WHERE deleted_at IS NULL) AS schools_total,
		  (SELECT count(*) FROM schools WHERE deleted_at IS NULL AND is_active) AS schools_active,
		  (SELECT count(DISTINCT e.school_id) FROM entitlements e WHERE `+effectiveTrial+`) AS trial_schools,
		  (SELECT count(DISTINCT e.school_id) FROM entitlements e WHERE e.product = 'admin' AND e.source = 'payment'
		     AND `+activeEntitlement+`) AS paying_admin,
		  (SELECT count(DISTINCT e.school_id) FROM entitlements e WHERE e.product = 'learning' AND e.source = 'payment'
		     AND `+activeEntitlement+`) AS paying_learning,
		  (SELECT count(DISTINCT i.school_id) FROM invoices i WHERE i.kind IN ('exam_event', 'exam_event_addon')
		     AND i.status = 'paid' AND i.amount > 0 AND i.paid_at >= @ss) AS paying_exam,
		  (SELECT coalesce(sum(i.amount), 0) FROM invoices i WHERE i.status = 'paid' AND i.paid_at >= @ms AND i.paid_at <= @now) AS revenue_month,
		  (SELECT coalesce(sum(i.amount), 0) FROM invoices i WHERE i.status = 'paid' AND i.paid_at >= @ss AND i.paid_at <= @now) AS revenue_semester,
		  (SELECT count(*) FROM invoices i WHERE i.status = 'unpaid') AS unpaid_count,
		  (SELECT coalesce(sum(i.amount), 0) FROM invoices i WHERE i.status = 'unpaid') AS unpaid_total,
		  (SELECT count(*) FROM invoices i WHERE i.status = 'unpaid' AND i.due_at < @now) AS overdue_count,
		  (SELECT coalesce(sum(i.amount), 0) FROM invoices i WHERE i.status = 'unpaid' AND i.due_at < @now) AS overdue_total,
		  (SELECT count(*) FROM exam_events ev WHERE ev.status IN ('active', 'awaiting_payment') AND NOT ev.is_legacy
		     AND ev.starts_on > @today AND ev.starts_on <= @hzd) AS upcoming_events,
		  (SELECT count(*) FROM exam_events ev WHERE ev.status = 'active' AND NOT ev.is_legacy
		     AND ev.starts_on <= @today AND ev.ends_on >= @today) AS active_events_now,
		  (SELECT coalesce(sum(ev.paid_participants), 0) FROM exam_events ev WHERE ev.status = 'active' AND NOT ev.is_legacy
		     AND ev.ends_on >= @today AND ev.starts_on <= @hzd) AS participants_next`, args).Scan(d).Error
	return d, err
}

func (r *gormRepository) Revenue(ctx context.Context, from, to time.Time) ([]RevenueRow, error) {
	rows := []RevenueRow{}
	err := r.conn(ctx).Raw(`
		SELECT `+invoiceProduct+` AS product, coalesce(sum(i.amount), 0) AS amount
		FROM invoices i
		LEFT JOIN entitlements e ON i.kind = 'subscription' AND e.id = i.ref_id
		WHERE i.status = 'paid' AND i.paid_at >= ? AND i.paid_at <= ?
		GROUP BY 1 ORDER BY 1`, from, to).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Expiring(ctx context.Context, now, until time.Time, limit int) ([]EntitlementRow, error) {
	rows := []EntitlementRow{}
	err := r.conn(ctx).Raw(`
		SELECT e.id, e.school_id, sc.name AS school_name, e.product, e.source, e.status, e.valid_from, e.valid_until,
		       p.name AS plan_name, i.number AS invoice_number, e.notes, e.created_at
		FROM entitlements e
		JOIN schools sc ON sc.id = e.school_id AND sc.deleted_at IS NULL
		LEFT JOIN plans p ON p.id = e.plan_id
		LEFT JOIN invoices i ON i.id = e.invoice_id
		WHERE e.status = 'active' AND e.valid_until > @now AND e.valid_until <= @until AND `+notSuperseded+`
		ORDER BY e.valid_until, sc.name
		LIMIT @limit`, map[string]any{"now": now, "until": until, "limit": limit}).Scan(&rows).Error
	return rows, err
}

// ScheduleLoads: jadwal (bukan batal) dalam event aktif atau menunggu pembayaran yang jendelanya
// beririsan dengan [from, to), dengan jumlah peserta eligible.
func (r *gormRepository) ScheduleLoads(ctx context.Context, from, to time.Time) ([]ScheduleLoad, error) {
	rows := []ScheduleLoad{}
	err := r.conn(ctx).Raw(`
		SELECT s.id, s.school_id, s.starts_at, s.ends_at,
		       (SELECT count(*) FROM exam_participants p WHERE p.schedule_id = s.id AND p.status = 'eligible') AS participants
		FROM exam_schedules s
		JOIN exam_events ev ON ev.id = s.exam_event_id
		JOIN schools sc ON sc.id = s.school_id AND sc.deleted_at IS NULL
		WHERE s.status <> 'cancelled' AND ev.status IN ('active', 'awaiting_payment')
		  AND s.starts_at < ? AND s.ends_at > ?`, to, from).Scan(&rows).Error
	return rows, err
}
