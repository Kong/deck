package integration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const missingConsumerFile = "testdata/render/006-skip-reference-validation/missing-consumer.yaml"

func Test_RenderSkipPluginReferenceValidation(t *testing.T) {
	skipWhenKonnect(t)

	t.Run("fails by default when a plugin references an unknown consumer", func(t *testing.T) {
		_, err := render(missingConsumerFile)
		require.Error(t, err)
		require.ErrorContains(t, err, "004a666e-66c0-47e9-9123-b5639f0707c9")
		require.ErrorContains(t, err, "entity not found")
	})

	t.Run("keeps the raw consumer reference with the flag", func(t *testing.T) {
		output, err := render(missingConsumerFile, "--skip-plugin-reference-validation")
		require.NoError(t, err)
		assert.Contains(t, output, "consumer: 004a666e-66c0-47e9-9123-b5639f0707c9")
		assert.Contains(t, output, "name: rate-limiting-advanced")
	})
}

func Test_ValidateSkipPluginReferenceValidation(t *testing.T) {
	skipWhenKonnect(t)

	t.Run("fails by default when a plugin references an unknown consumer", func(t *testing.T) {
		err := validate(false, missingConsumerFile)
		require.Error(t, err)
		require.ErrorContains(t, err, "entity not found")
	})

	t.Run("passes with the flag", func(t *testing.T) {
		require.NoError(t, validate(false, missingConsumerFile, "--skip-plugin-reference-validation"))
	})
}
