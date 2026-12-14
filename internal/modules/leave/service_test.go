package leave

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type fakeRepo struct {
	students map[uuid.UUID]*StudentRef
	items    map[uuid.UUID]*Request
	files    map[uuid.UUID][]uuid.UUID
}

func (r *fakeRepo) StudentByUser(_ context.Context, userID uuid.UUID) (*StudentRef, error) {
	if s, ok := r.students[userID]; ok {
		return s, nil
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) AttachedMedia(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, fs := range r.files {
		for _, f := range fs {
			for _, id := range ids {
				if f == id {
					out = append(out, id)
				}
			}
		}
	}
	return out, nil
}

// Create meniru EXCLUDE ex_lr_no_overlap.
func (r *fakeRepo) Create(_ context.Context, req *Request, ids []uuid.UUID) error {
	for _, x := range r.items {
		active := x.Status == StatusPending || x.Status == StatusApproved
		if active && x.StudentID == req.StudentID && !x.EndDate.Before(req.StartDate) && !req.EndDate.Before(x.StartDate) {
			return ErrOverlap
		}
	}
	req.ID = uuid.New()
	cp := *req
	r.items[req.ID] = &cp
	r.files[req.ID] = ids
	return nil
}

func (r *fakeRepo) Find(_ context.Context, schoolID, id uuid.UUID) (*Row, error) {
	x, ok := r.items[id]
	if !ok || x.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	return &Row{Request: *x, FileCount: len(r.files[id])}, nil
}

func (r *fakeRepo) List(context.Context, ListFilter) ([]Row, int64, error) { return nil, 0, nil }

func (r *fakeRepo) Files(_ context.Context, ids []uuid.UUID) ([]FileRow, error) {
	out := []FileRow{}
	for _, id := range ids {
		for _, m := range r.files[id] {
			out = append(out, FileRow{LeaveRequestID: id, MediaID: m})
		}
	}
	return out, nil
}

func (r *fakeRepo) Approve(_ context.Context, schoolID, id, admin uuid.UUID, note *string, at time.Time) (*Request, error) {
	x, ok := r.items[id]
	if !ok || x.SchoolID != schoolID || x.Status != StatusPending {
		return nil, nil
	}
	x.Status, x.DecidedBy, x.DecidedAt, x.DecisionNote = StatusApproved, &admin, &at, note
	cp := *x
	return &cp, nil
}

func (r *fakeRepo) Reject(_ context.Context, schoolID, id, admin uuid.UUID, note string, at time.Time) (bool, error) {
	x, ok := r.items[id]
	if !ok || x.SchoolID != schoolID || x.Status != StatusPending {
		return false, nil
	}
	x.Status, x.DecidedBy, x.DecidedAt, x.DecisionNote = StatusRejected, &admin, &at, &note
	return true, nil
}

func (r *fakeRepo) Cancel(_ context.Context, schoolID, id, by uuid.UUID, from string, note *string, at time.Time) (bool, error) {
	x, ok := r.items[id]
	if !ok || x.SchoolID != schoolID || x.Status != from {
		return false, nil
	}
	x.Status, x.CancelledBy, x.CancelledAt, x.CancelNote = StatusCancelled, &by, &at, note
	return true, nil
}

type fakeEffects struct {
	rules    Rules
	today    date.Date
	schoolOK bool
	applied  []Effect
	revoked  []Effect
}

func (f *fakeEffects) Rules(context.Context, uuid.UUID) (*Rules, date.Date, error) {
	r := f.rules
	return &r, f.today, nil
}
func (f *fakeEffects) CountSchoolDays(context.Context, uuid.UUID, date.Date, date.Date) (int, error) {
	if f.schoolOK {
		return 1, nil
	}
	return 0, nil
}
func (f *fakeEffects) ApplyLeave(_ context.Context, in Effect) (int, error) {
	f.applied = append(f.applied, in)
	return 3, nil
}
func (f *fakeEffects) RevokeLeave(_ context.Context, in Effect) (int, error) {
	f.revoked = append(f.revoked, in)
	return 2, nil
}

// fakeProofs: bukti milik uploader tertentu.
type fakeProofs map[uuid.UUID]uuid.UUID

func (p fakeProofs) LeaveProofs(_ context.Context, _, uploader uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range ids {
		if p[id] == uploader {
			out = append(out, id)
		}
	}
	return out, nil
}
func (p fakeProofs) SignedURL(context.Context, uuid.UUID, uuid.UUID) (string, time.Time, error) {
	return "https://signed", time.Time{}, nil
}

type fakePerms map[uuid.UUID]bool

func (p fakePerms) HasPermission(_ context.Context, roleID uuid.UUID, menu, _ string) (bool, error) {
	return menu == menuLeaves && p[roleID], nil
}

type noTx struct{}

func (noTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

type fixture struct {
	svc     *Service
	repo    *fakeRepo
	eff     *fakeEffects
	school  uuid.UUID
	student identity.Identity
	other   identity.Identity
	admin   identity.Identity
	proof   uuid.UUID
}

func newFixture() *fixture {
	f := &fixture{school: uuid.New(), proof: uuid.New()}
	f.student = identity.Identity{UserID: uuid.New(), RoleID: uuid.New(), SchoolID: &f.school, RoleCode: identity.RoleStudent}
	f.other = identity.Identity{UserID: uuid.New(), RoleID: f.student.RoleID, SchoolID: &f.school, RoleCode: identity.RoleStudent}
	f.admin = identity.Identity{UserID: uuid.New(), RoleID: uuid.New(), SchoolID: &f.school, RoleCode: "attendance_admin"}
	f.repo = &fakeRepo{items: map[uuid.UUID]*Request{}, files: map[uuid.UUID][]uuid.UUID{}, students: map[uuid.UUID]*StudentRef{
		f.student.UserID: {ID: uuid.New(), SchoolID: f.school},
		f.other.UserID:   {ID: uuid.New(), SchoolID: f.school},
	}}
	f.eff = &fakeEffects{rules: Rules{ProofRequired: true, MaxDays: 14, BackdateDays: 3, Timezone: "Asia/Jakarta"},
		today: date.MustParse("2026-10-19"), schoolOK: true}
	f.svc = NewService(f.repo, f.eff, fakeProofs{f.proof: f.student.UserID}, fakePerms{f.admin.RoleID: true}, noTx{},
		clock.NewFake(time.Date(2026, 10, 19, 1, 0, 0, 0, time.UTC)))
	return f
}

func (f *fixture) req(start, end string) CreateRequest {
	return CreateRequest{LeaveType: TypeSick, StartDate: start, EndDate: end, Reason: "Demam tinggi", MediaIDs: []uuid.UUID{f.proof}}
}

func errCode(err error) string {
	if ae, ok := apperror.As(err); ok {
		return string(ae.Code)
	}
	return ""
}

func TestCreateValidation(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	r := f.req("2026-10-20", "2026-10-22")
	r.Reason = "  a "
	_, err := f.svc.Create(ctx, f.student, r)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "alasan minimal 3 karakter setelah trim")

	_, err = f.svc.Create(ctx, f.student, f.req("2026-10-22", "2026-10-20"))
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "end < start")

	_, err = f.svc.Create(ctx, f.student, f.req("2026-10-15", "2026-10-16"))
	assert.Equal(t, "LEAVE_BACKDATE_EXCEEDED", errCode(err))
	_, err = f.svc.Create(ctx, f.student, f.req("2026-10-16", "2026-10-16"))
	require.NoError(t, err, "tepat 3 hari ke belakang masih boleh")

	_, err = f.svc.Create(ctx, f.student, f.req("2026-11-01", "2026-11-15"))
	assert.Equal(t, "LEAVE_RANGE_TOO_LONG", errCode(err), "15 hari > 14")

	f.eff.schoolOK = false
	_, err = f.svc.Create(ctx, f.student, f.req("2026-11-07", "2026-11-08"))
	assert.Equal(t, "LEAVE_NO_SCHOOL_DAY", errCode(err))
	f.eff.schoolOK = true

	noProof := f.req("2026-11-02", "2026-11-03")
	noProof.MediaIDs = nil
	_, err = f.svc.Create(ctx, f.student, noProof)
	assert.Equal(t, "LEAVE_PROOF_REQUIRED", errCode(err))

	foreign := f.req("2026-11-02", "2026-11-03")
	foreign.MediaIDs = []uuid.UUID{uuid.New()}
	_, err = f.svc.Create(ctx, f.student, foreign)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "bukti bukan milik siswa")

	tooMany := f.req("2026-11-02", "2026-11-03")
	tooMany.MediaIDs = []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	_, err = f.svc.Create(ctx, f.student, tooMany)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "maksimal 3 bukti")

	_, err = f.svc.Create(ctx, f.student, f.req("2026-11-02", "2026-11-03"))
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "bukti sudah terlampir pada izin lain")

	f.svc.proofs = fakeProofs{}
	f.eff.rules.ProofRequired = false
	overlap := f.req("2026-10-16", "2026-10-17")
	overlap.MediaIDs = nil
	_, err = f.svc.Create(ctx, f.student, overlap)
	ae, _ := apperror.As(err)
	require.NotNil(t, ae)
	assert.Equal(t, "LEAVE_OVERLAP", string(ae.Code))
	assert.Equal(t, 409, ae.HTTPStatus())

	_, err = f.svc.Create(ctx, f.admin, overlap)
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden), "bukan siswa")
}

func TestDecisionFlow(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	lr, err := f.svc.Create(ctx, f.student, f.req("2026-10-20", "2026-10-22"))
	require.NoError(t, err)
	assert.Equal(t, StatusPending, lr.Status)
	assert.Equal(t, 3, lr.Days)

	// Akses: pemilik dan admin; siswa lain 404.
	_, err = f.svc.Get(ctx, f.other, nil, lr.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))
	_, err = f.svc.Get(ctx, f.student, nil, lr.ID)
	require.NoError(t, err)
	_, err = f.svc.FileURL(ctx, f.admin, nil, lr.ID, f.proof)
	require.NoError(t, err)
	_, err = f.svc.FileURL(ctx, f.admin, nil, lr.ID, uuid.New())
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound), "berkas bukan milik izin ini")

	_, err = f.svc.Reject(ctx, f.admin, nil, lr.ID, DecisionRequest{Note: " "})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "alasan penolakan wajib")

	ok, err := f.svc.Approve(ctx, f.admin, nil, lr.ID, DecisionRequest{})
	require.NoError(t, err)
	assert.Equal(t, StatusApproved, ok.Status)
	assert.Equal(t, 3, *ok.AppliedDays)
	require.Len(t, f.eff.applied, 1)
	assert.Equal(t, TypeSick, f.eff.applied[0].LeaveType)

	_, err = f.svc.Approve(ctx, f.admin, nil, lr.ID, DecisionRequest{})
	assert.Equal(t, "LEAVE_NOT_PENDING", errCode(err), "keputusan ganda ditolak 409")
	_, err = f.svc.Cancel(ctx, f.student, lr.ID)
	assert.Equal(t, "LEAVE_NOT_PENDING", errCode(err), "siswa tidak bisa membatalkan izin yang disetujui")

	_, err = f.svc.Revoke(ctx, f.admin, nil, lr.ID, DecisionRequest{})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))
	rv, err := f.svc.Revoke(ctx, f.admin, nil, lr.ID, DecisionRequest{Note: "Surat palsu"})
	require.NoError(t, err)
	assert.Equal(t, StatusCancelled, rv.Status)
	require.Len(t, f.eff.revoked, 1)
	assert.Equal(t, f.admin.UserID, *f.repo.items[lr.ID].CancelledBy)
	assert.NotNil(t, f.repo.items[lr.ID].DecidedBy, "data persetujuan asli tetap ada")

	// Pembatalan oleh siswa saat pending.
	f.svc.proofs = fakeProofs{}
	f.eff.rules.ProofRequired = false
	r2 := f.req("2026-10-26", "2026-10-26")
	r2.MediaIDs = nil
	lr2, err := f.svc.Create(ctx, f.student, r2)
	require.NoError(t, err)
	_, err = f.svc.Cancel(ctx, f.other, lr2.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound), "bukan miliknya")
	c, err := f.svc.Cancel(ctx, f.student, lr2.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusCancelled, c.Status)

	// Penolakan tidak menyentuh presensi.
	lr3, err := f.svc.Create(ctx, f.student, r2)
	require.NoError(t, err, "izin dibatalkan tidak lagi menghalangi tanggal yang sama")
	rj, err := f.svc.Reject(ctx, f.admin, nil, lr3.ID, DecisionRequest{Note: "Tanpa keterangan jelas"})
	require.NoError(t, err)
	assert.Equal(t, StatusRejected, rj.Status)
	assert.Len(t, f.eff.applied, 1)

	platform := identity.Identity{UserID: uuid.New(), RoleID: f.admin.RoleID, RoleCode: identity.RoleSuperAdmin}
	_, err = f.svc.Approve(ctx, platform, &f.school, lr3.ID, DecisionRequest{})
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
	assert.False(t, errors.Is(err, ErrNotFound))
}
