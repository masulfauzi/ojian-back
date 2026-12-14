package audit

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildWithMeta(t *testing.T) {
	actor, imp, school := uuid.New(), uuid.New(), uuid.New()
	ctx := WithMeta(context.Background(), Meta{ActorUserID: &actor, ActorRole: "school_admin", ImpersonatorID: &imp,
		IP: "10.0.0.1", UserAgent: strings.Repeat("a", 600), RequestID: "req-1"})
	row, err := Build(ctx, Entry{SchoolID: School(school), Action: "invoice.mark_paid", EntityType: "invoice",
		EntityID: ID(school), Changes: map[string]any{"status": "paid"}})
	require.NoError(t, err)
	assert.Equal(t, &actor, row.ActorUserID)
	assert.Equal(t, "school_admin", row.ActorRole)
	assert.Equal(t, &imp, row.ImpersonatorUserID)
	assert.Equal(t, &school, row.SchoolID)
	assert.Equal(t, "10.0.0.1", *row.IP)
	assert.Len(t, *row.UserAgent, maxUserAgent, "user agent dipotong")
	assert.Equal(t, "req-1", *row.RequestID)
	assert.JSONEq(t, `{"status":"paid"}`, string(row.Changes))
}

func TestBuildSystemAndValidation(t *testing.T) {
	row, err := Build(context.Background(), Entry{Action: "exam_event.close", EntityType: "exam_event"})
	require.NoError(t, err)
	assert.Nil(t, row.ActorUserID)
	assert.Equal(t, RoleSystem, row.ActorRole)
	assert.Nil(t, row.IP)
	assert.Nil(t, row.EntityID)
	assert.JSONEq(t, `{}`, string(row.Changes))

	actor := uuid.New()
	row, err = Build(WithMeta(context.Background(), Meta{ActorUserID: &actor}), Entry{Action: "a.b", EntityType: "x"})
	require.NoError(t, err)
	assert.Equal(t, "unknown", row.ActorRole)

	_, err = Build(context.Background(), Entry{EntityType: "invoice"})
	assert.Error(t, err)
	_, err = Build(context.Background(), Entry{Action: "a.b", EntityType: "x", Changes: func() {}})
	assert.Error(t, err, "changes yang tidak bisa di-JSON-kan")
}

func TestMetaFrom(t *testing.T) {
	m, ok := MetaFrom(context.Background())
	assert.False(t, ok)
	assert.Equal(t, RoleSystem, m.ActorRole)
	m, ok = MetaFrom(WithMeta(context.Background(), Meta{ActorRole: "teacher"}))
	assert.True(t, ok)
	assert.Equal(t, "teacher", m.ActorRole)
}

func TestDiff(t *testing.T) {
	type plan struct {
		Name  string  `json:"name"`
		Price float64 `json:"price"`
		Note  *string `json:"note,omitempty"`
	}
	n := "baru"
	d := Diff(plan{Name: "A", Price: 1000}, plan{Name: "A", Price: 1500, Note: &n})
	assert.Equal(t, map[string]any{"price": float64(1000), "note": nil}, d.Before)
	assert.Equal(t, map[string]any{"price": float64(1500), "note": "baru"}, d.After)
	assert.False(t, d.Empty())

	assert.True(t, Diff(plan{Name: "A"}, plan{Name: "A"}).Empty())
	assert.True(t, Diff(map[string]any{"x": 1}, map[string]any{"x": 1.0}).Empty(), "angka dinormalkan lewat JSON")
	assert.Equal(t, map[string]any{"x": float64(1)}, Diff(nil, map[string]any{"x": 1}).After)
}

func TestOrNop(t *testing.T) {
	assert.IsType(t, Nop{}, OrNop(nil))
	s := &Store{}
	assert.Same(t, s, OrNop(s))
	assert.NoError(t, Nop{}.Record(context.Background(), Entry{}))
}
