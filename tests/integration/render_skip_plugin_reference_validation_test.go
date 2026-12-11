package integration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_RenderSkipPluginReferenceValidation(t *testing.T) {
	skipWhenKonnect(t)

	inputFiles := []string{
		"testdata/render/006-skip-plugin-reference-validation/consumer.yaml",
		"testdata/render/006-skip-plugin-reference-validation/plugin.yaml",
	}

	t.Run("fails by default on a dangling plugin reference", func(t *testing.T) {
		_, err := render(inputFiles...)
		require.Error(t, err)
		require.ErrorContains(t, err, "ed2c26f8-03f6-49d4-beaa-87114baee404")
	})

	t.Run("keeps the dangling reference as-is when skipped", func(t *testing.T) {
		output, err := render(append(inputFiles, "--skip-plugin-reference-validation")...)
		require.NoError(t, err)

		expected, err := readFile("testdata/render/006-skip-plugin-reference-validation/expected.yaml")
		require.NoError(t, err)
		assert.Equal(t, expected, output)
	})
}
