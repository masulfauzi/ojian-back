package app

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"github.com/masulfauzi/ojian-back/internal/modules/role"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// Role kustom dengan kode milik role sistem tidak mewarisi aturan data role sistem itu.
func TestEffectiveCode(t *testing.T) {
	school := uuid.New()
	assert.Equal(t, "principal", effectiveCode(role.RoleInfo{Code: identity.RolePrincipal, IsSystem: true}))
	assert.Equal(t, "wali_kelas", effectiveCode(role.RoleInfo{Code: "wali_kelas", SchoolID: &school}))
	for _, code := range identity.SystemRoleCodes {
		got := effectiveCode(role.RoleInfo{Code: code, SchoolID: &school})
		assert.NotContains(t, identity.SystemRoleCodes, got)
		assert.LessOrEqual(t, len(got), 50, "muat di audit_logs.actor_role")
	}
}
