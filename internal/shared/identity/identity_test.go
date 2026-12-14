package identity

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
)

func TestSchoolScope(t *testing.T) {
	mine, other := uuid.New(), uuid.New()
	schoolUser := Identity{UserID: uuid.New(), SchoolID: &mine}
	platform := Identity{UserID: uuid.New()}

	got, err := schoolUser.SchoolScope(nil)
	require.NoError(t, err)
	assert.Equal(t, mine, got)

	_, err = schoolUser.SchoolScope(&other)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))

	_, err = platform.SchoolScope(nil)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))

	got, err = platform.SchoolScope(&other)
	require.NoError(t, err)
	assert.Equal(t, other, got)
}
