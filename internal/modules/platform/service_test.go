package platform

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

func TestSummarize(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	ptr := func(t time.Time) *time.Time { return &t }

	products, trial := Summarize(nil, now, loc)
	assert.Empty(t, products)
	assert.Equal(t, TrialStatus{Status: "none"}, trial)

	ents := []EntitlementRow{
		{Product: "admin", Source: "trial", Status: "active", ValidFrom: now.Add(-20 * day), ValidUntil: ptr(now.Add(10 * day))},
		{Product: "learning", Source: "trial", Status: "active", ValidFrom: now.Add(-20 * day), ValidUntil: ptr(now.Add(10 * day))},
		{Product: "learning", Source: "payment", Status: "active", ValidFrom: now.Add(-5 * day), ValidUntil: ptr(now.Add(40 * day))},
		{Product: "learning", Source: "payment", Status: "pending", ValidFrom: now.Add(-5 * day), ValidUntil: ptr(now.Add(100 * day))},
		{Product: "exam", Source: "trial", Status: "active", ValidFrom: now.Add(-20 * day)},
	}
	products, trial = Summarize(ents, now, loc)
	require.Len(t, products, 2)
	assert.Equal(t, "admin", products[0].Product)
	assert.Equal(t, "trial", products[0].Source)
	assert.Equal(t, 10, *products[0].DaysLeft)
	assert.Equal(t, "learning", products[1].Product)
	assert.Equal(t, "payment", products[1].Source, "berbayar mengalahkan trial; pending diabaikan")
	assert.Equal(t, 40, *products[1].DaysLeft)
	assert.Equal(t, loc, products[1].ValidFrom.Location())
	assert.Equal(t, "active", trial.Status)
	assert.True(t, trial.ExamTrialAvailable)
	require.NotNil(t, trial.EndsAt)
	assert.True(t, trial.EndsAt.Equal(now.Add(10*day)))

	expired := []EntitlementRow{
		{Product: "admin", Source: "trial", Status: "active", ValidFrom: now.Add(-40 * day), ValidUntil: ptr(now.Add(-10 * day))},
		{Product: "exam", Source: "trial", Status: "expired", ValidFrom: now.Add(-40 * day)},
		{Product: "admin", Source: "manual", Status: "active", ValidFrom: now.Add(day), ValidUntil: ptr(now.Add(30 * day))},
	}
	products, trial = Summarize(expired, now, loc)
	assert.Empty(t, products, "trial habis dan manual belum mulai")
	assert.Equal(t, "expired", trial.Status)
	assert.Nil(t, trial.EndsAt)
	assert.False(t, trial.ExamTrialAvailable)
}

func TestSummarizePaidBeatsLongerTrial(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	mk := func(prod, source string, days int) EntitlementRow {
		until := now.Add(time.Duration(days) * day)
		return EntitlementRow{Product: prod, Source: source, Status: "active", ValidFrom: now.Add(-day), ValidUntil: &until}
	}
	admin, learning := mk("admin", "trial", 25), mk("learning", "trial", 29)
	paidAdmin, paidLearning := mk("admin", "manual", 4), mk("learning", "payment", 4)

	for name, ents := range map[string][]EntitlementRow{
		"trial dulu":    {admin, learning, paidAdmin, paidLearning},
		"berbayar dulu": {paidLearning, paidAdmin, learning, admin},
	} {
		products, trial := Summarize(ents, now, loc)
		require.Len(t, products, 2, name)
		assert.Equal(t, "manual", products[0].Source, name)
		assert.Equal(t, "payment", products[1].Source, name)
		assert.Equal(t, 4, *products[1].DaysLeft, name)
		assert.Equal(t, "expired", trial.Status, "semua produk berbayar (%s)", name)
		assert.Nil(t, trial.EndsAt, name)

		// Langganan habis, trial masih berjalan: kembali trial.
		products, trial = Summarize(ents, now.Add(5*day), loc)
		require.Len(t, products, 2, name)
		assert.Equal(t, "trial", products[0].Source, name)
		assert.Equal(t, "active", trial.Status, name)
		assert.True(t, trial.EndsAt.Equal(now.Add(29*day)), name)
	}

	// Hanya pembelajaran yang berbayar: trial administrasi masih berjalan dan menentukan ends_at.
	_, trial := Summarize([]EntitlementRow{learning, admin, paidLearning}, now, loc)
	assert.Equal(t, "active", trial.Status)
	assert.True(t, trial.EndsAt.Equal(now.Add(25*day)), "trial pembelajaran yang tertutup langganan tidak dihitung")
}

func TestPeriodStarts(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	m, s := periodStarts(time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC), loc) // 1 Jan 2027 01:00 WIB
	assert.Equal(t, time.Date(2027, 1, 1, 0, 0, 0, 0, loc), m)
	assert.Equal(t, time.Date(2027, 1, 1, 0, 0, 0, 0, loc), s)
	m, s = periodStarts(time.Date(2026, 9, 15, 3, 0, 0, 0, time.UTC), loc)
	assert.Equal(t, time.Date(2026, 9, 1, 0, 0, 0, 0, loc), m)
	assert.Equal(t, time.Date(2026, 7, 1, 0, 0, 0, 0, loc), s)
}

func TestPlatformOnly(t *testing.T) {
	svc := NewService(nil, nil, nil, nil)
	school := uuid.New()
	schoolUser := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleSchoolAdmin}
	imp := schoolUser
	imp.ImpersonatorID = &imp.UserID
	for _, actor := range []identity.Identity{schoolUser, imp} {
		_, _, err := svc.Schools(context.Background(), actor, SchoolQuery{})
		assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
		_, err = svc.Dashboard(context.Background(), actor)
		assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
		_, err = svc.ExamCalendar(context.Background(), actor, "", "")
		assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
	}
}

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

func TestExamCalendarValidation(t *testing.T) {
	svc := NewService(nil, nil, fixedClock(time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)), nil)
	platformUser := identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}
	for _, tc := range [][2]string{{"x", ""}, {"2026-12-20", "2026-12-19"}, {"2026-12-01", "2027-03-03"}} {
		_, err := svc.ExamCalendar(context.Background(), platformUser, tc[0], tc[1])
		assert.True(t, apperror.HasCode(err, apperror.CodeValidation), tc)
	}
	_, _, err := svc.Schools(context.Background(), platformUser, SchoolQuery{Trial: "maybe", Product: "core", Sort: "x"})
	ae, ok := apperror.As(err)
	require.True(t, ok)
	assert.Len(t, ae.Fields, 3)
}
