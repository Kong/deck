//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/kong/go-database-reconciler/pkg/utils"
	"github.com/kong/go-kong/kong"
	"github.com/stretchr/testify/require"
)

// test scope:
//
//   - AI Gateway >=2.2.0
//
// ai_model is only available on AI Gateway instances, so this test is skipped
// on regular Kong / Kong Enterprise and on Konnect.
func Test_Sync_AIModels(t *testing.T) {
	runWhenAIGateway(t, ">=2.2.0")
	setup(t)

	client, err := getTestClient()
	require.NoError(t, err)
	ctx := context.Background()

	// AIModel CreatedAt/UpdatedAt are server-assigned timestamps.
	ignoreFields := []cmp.Option{
		cmpopts.IgnoreFields(kong.AIModel{}, "CreatedAt", "UpdatedAt"),
	}

	tests := []struct {
		name          string
		kongFile      string
		expectedState utils.KongRawState
	}{
		{
			name:     "creates ai_models",
			kongFile: "testdata/sync/056-ai-models/kong.yaml",
			expectedState: utils.KongRawState{
				AIModels: []*kong.AIModel{
					{
						ID:    kong.String("3c9d1e2f-4a5b-6c7d-8e9f-0a1b2c3d4e5f"),
						Name:  kong.String("claude-opus"),
						Alias: kong.String("@anthropic/claude-opus"),
						Tags:  kong.StringSlice("ai", "anthropic"),
					},
					{
						ID:    kong.String("8b4a7b3e-1b2c-4d5e-9f6a-0c1d2e3f4a5b"),
						Name:  kong.String("gpt-5"),
						Alias: kong.String("@openai/gpt-5"),
					},
				},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			err := sync(ctx, tc.kongFile)
			require.NoError(t, err)

			testKongState(t, client, false, false, tc.expectedState, ignoreFields)

			// re-sync with no error
			err = sync(ctx, tc.kongFile)
			require.NoError(t, err)
		})
	}
}

// aiSyncTestCase pairs an AI Gateway source (inputFile) with its pre-converted
// Kong configuration (outputFile) for Test_AISync.
type aiSyncTestCase struct {
	name       string
	inputFile  string
	outputFile string
}

// runAISyncCases exercises `deck ai sync`, which converts an AI Gateway state
// file to Kong configuration and syncs it directly to Kong.
//
// The testdata under testdata/file_ai2kong/<case> holds an AI Gateway source
// (input.yaml) alongside its converted Kong configuration (output.yaml). Since
// `ai sync` is the equivalent of `deck file ai2kong` followed by
// `deck gateway sync`, syncing input.yaml via `ai sync` must reach exactly the
// same AI-managed Kong state as syncing output.yaml directly. Both commands
// convert for the same version by default, so the cases run `ai sync` with its
// defaults.
//
// The fixtures whose models would convert to version-specific entities set
// config.model.listed false, keeping their conversions identical on every
// supported gateway. Version-specific conversion is covered by
// Test_AISync_MinRuntimeVersion.
//
// State is compared via `deck gateway dump` (scoped to the managed_by:deck-ai
// tag, IDs stripped) so the comparison is independent of server-assigned IDs.
func runAISyncCases(t *testing.T, tests []aiSyncTestCase) {
	t.Helper()
	ctx := context.Background()

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			require.NoError(t, sync(ctx, tc.outputFile))
			expected, err := dump("--select-tag", managedByAIDeckTag, "-o", "-")
			require.NoError(t, err)

			reset(t)
			require.NoError(t, aiSync(ctx, tc.inputFile))
			afterSync, err := dump("--select-tag", managedByAIDeckTag, "-o", "-")
			require.NoError(t, err)
			assertAIStateEqual(t, expected, afterSync)

			// Re-syncing must succeed and keep the state consistent.
			require.NoError(t, aiSync(ctx, tc.inputFile))
			afterResync, err := dump("--select-tag", managedByAIDeckTag, "-o", "-")
			require.NoError(t, err)
			assertAIStateEqual(t, afterSync, afterResync)
		})
	}
}

func Test_AISync(t *testing.T) {
	runWhenAIGateway(t, ">=2.2.0")
	setup(t)

	runAISyncCases(t, []aiSyncTestCase{
		{
			name:       "models",
			inputFile:  "testdata/file_ai2kong/01-models/input.yaml",
			outputFile: "testdata/file_ai2kong/01-models/output.yaml",
		},
		{
			name:       "identity and policies",
			inputFile:  "testdata/file_ai2kong/02-identity-and-policies/input.yaml",
			outputFile: "testdata/file_ai2kong/02-identity-and-policies/output.yaml",
		},
		{
			name:       "agents",
			inputFile:  "testdata/file_ai2kong/03-agents/input.yaml",
			outputFile: "testdata/file_ai2kong/03-agents/output.yaml",
		},
		{
			name:       "mcp",
			inputFile:  "testdata/file_ai2kong/04-mcp/input.yaml",
			outputFile: "testdata/file_ai2kong/04-mcp/output.yaml",
		},
		{
			name:       "auth strategies",
			inputFile:  "testdata/file_ai2kong/05-auth-strategies/input.yaml",
			outputFile: "testdata/file_ai2kong/05-auth-strategies/output.yaml",
		},
		{
			name:       "certificate and SNI",
			inputFile:  "testdata/file_ai2kong/06-certificate-and-sni/input.yaml",
			outputFile: "testdata/file_ai2kong/06-certificate-and-sni/output.yaml",
		},
		{
			name:       "ca certificates",
			inputFile:  "testdata/file_ai2kong/07-ca-certificates/input.yaml",
			outputFile: "testdata/file_ai2kong/07-ca-certificates/output.yaml",
		},
		{
			name:       "model cost lists",
			inputFile:  "testdata/file_ai2kong/08-model-cost-lists/input.yaml",
			outputFile: "testdata/file_ai2kong/08-model-cost-lists/output.yaml",
		},
		{
			name:       "mcp protocol 2.1 fields",
			inputFile:  "testdata/file_ai2kong/09-mcp-protocol-2-1-fields/input.yaml",
			outputFile: "testdata/file_ai2kong/09-mcp-protocol-2-1-fields/output.yaml",
		},
		{
			name:       "auth strategy bearer header",
			inputFile:  "testdata/file_ai2kong/10-auth-strategy-bearer-header/input.yaml",
			outputFile: "testdata/file_ai2kong/10-auth-strategy-bearer-header/output.yaml",
		},
		{
			name:       "policy condition",
			inputFile:  "testdata/file_ai2kong/11-policy-condition/input.yaml",
			outputFile: "testdata/file_ai2kong/11-policy-condition/output.yaml",
		},
		{
			name:       "skills api",
			inputFile:  "testdata/file_ai2kong/12-skills-api/input.yaml",
			outputFile: "testdata/file_ai2kong/12-skills-api/output.yaml",
		},
		{
			name:       "passthrough format",
			inputFile:  "testdata/file_ai2kong/13-passthrough-format/input.yaml",
			outputFile: "testdata/file_ai2kong/13-passthrough-format/output.yaml",
		},
		{
			name:       "typesafe provider decisions",
			inputFile:  "testdata/file_ai2kong/14-typesafe-decisions/input.yaml",
			outputFile: "testdata/file_ai2kong/14-typesafe-decisions/output.yaml",
		},
		{
			name:       "typesafe provider decisions with multiple aliases",
			inputFile:  "testdata/file_ai2kong/15-typesafe-decisions-multi-alias/input.yaml",
			outputFile: "testdata/file_ai2kong/15-typesafe-decisions-multi-alias/output.yaml",
		},
	})
}

func Test_AISync_AIGateway23(t *testing.T) {
	runWhenAIGateway(t, ">=2.3.0")
	setup(t)

	runAISyncCases(t, []aiSyncTestCase{
		// Token Vault is left out: its datastore is Konnect-only, so a
		// self-hosted gateway cannot serve it.
		{
			name:       "ai gateway 2.3 features",
			inputFile:  "testdata/file_ai2kong/17-ai-gateway-2.3/input.yaml",
			outputFile: "testdata/file_ai2kong/17-ai-gateway-2.3/output.yaml",
		},
	})
}

func Test_AISync_AIGateway24(t *testing.T) {
	runWhenAIGateway(t, ">=2.4.0")
	setup(t)

	runAISyncCases(t, []aiSyncTestCase{
		{
			name:       "ai gateway 2.4 features",
			inputFile:  "testdata/file_ai2kong/18-ai-gateway-2.4/input.yaml",
			outputFile: "testdata/file_ai2kong/18-ai-gateway-2.4/output.yaml",
		},
	})
}

// Test_AISync_CustomPolicy covers AI Gateway 2.2 custom_policies, which sync as
// a Kong custom plugin definition (config.custom_plugins) plus the plugin
// instance that references it. The definition (custom-policy.yaml) is synced
// on its own first and given pluginDefinitionSyncDelay to register with Kong
// -- syncing both in the same request races the plugin instance against the
// definition it depends on -- before the instance (policy.yaml) is synced.
func Test_AISync_CustomPolicy(t *testing.T) {
	runWhenAIGateway(t, ">=2.2.0")
	setup(t)

	ctx := context.Background()
	const (
		customPolicyFile = "testdata/file_ai2kong/16-custom-policy/custom-policy.yaml"
		policyFile       = "testdata/file_ai2kong/16-custom-policy/policy.yaml"
	)

	reset(t)
	require.NoError(t, aiSync(ctx, customPolicyFile, "--include-policy-definitions"))
	time.Sleep(pluginDefinitionSyncDelay)
	require.NoError(t, aiSync(ctx, policyFile, "--include-policy-definitions"))
	afterSync, err := dump("--select-tag", managedByAIDeckTag, "-o", "-", "--include-plugin-definitions")
	require.NoError(t, err)

	// Regular round trip validation: re-syncing the policy instance must
	// succeed and keep the state consistent.
	require.NoError(t, aiSync(ctx, policyFile, "--include-policy-definitions"))
	afterResync, err := dump("--select-tag", managedByAIDeckTag, "-o", "-", "--include-plugin-definitions")
	require.NoError(t, err)
	assertAIStateEqual(t, afterSync, afterResync)
}

// Test_AISync_MultipleFiles exercises `deck ai sync` with more than one source
// file, including a mix of formats (one YAML and one JSON).
func Test_AISync_MultipleFiles(t *testing.T) {
	runWhenAIGateway(t, ">=2.2.0")
	setup(t)

	ctx := context.Background()

	// One YAML source (an agent) and one JSON source (an MCP server); each
	// converts to distinctly-named Kong entities so the merge is conflict-free.
	inputFiles := []string{
		"testdata/ai_sync/01-multiple-files/input1.yaml",
		"testdata/ai_sync/01-multiple-files/input2.json",
	}
	outputFiles := []string{
		"testdata/ai_sync/01-multiple-files/output1.yaml",
		"testdata/ai_sync/01-multiple-files/output2.yaml",
	}

	reset(t)
	require.NoError(t, sync(ctx, outputFiles[0], outputFiles[1:]...))
	expected, err := dump("--select-tag", managedByAIDeckTag, "-o", "-")
	require.NoError(t, err)

	reset(t)
	require.NoError(t, aiSync(ctx, inputFiles...))
	afterSync, err := dump("--select-tag", managedByAIDeckTag, "-o", "-")
	require.NoError(t, err)
	assertAIStateEqual(t, expected, afterSync)

	// Re-syncing must succeed and keep the state consistent.
	require.NoError(t, aiSync(ctx, inputFiles...))
	afterResync, err := dump("--select-tag", managedByAIDeckTag, "-o", "-")
	require.NoError(t, err)
	assertAIStateEqual(t, afterSync, afterResync)
}

// Test_AISync_MinRuntimeVersion verifies that `ai sync --min-runtime-version`
// converts the sources for the given version: the ai-models-list plugin (an
// AI Gateway 2.4 feature) must be synced with the 2.4 default, and omitted
// with --min-runtime-version 2.2.
func Test_AISync_MinRuntimeVersion(t *testing.T) {
	runWhenAIGateway(t, ">=2.2.0")
	setup(t)

	ctx := context.Background()

	client, err := getTestClient()
	require.NoError(t, err)

	// The gateway's version decides whether the default conversion can sync.
	info, err := client.Root(ctx)
	require.NoError(t, err)
	gatewayVersion, err := kong.ParseSemanticVersion(kong.VersionFromInfo(info))
	require.NoError(t, err)
	inRange24, err := kong.NewRange(">=2.4.0")
	require.NoError(t, err)
	isAtLeast24 := inRange24(gatewayVersion)

	// 19-listed-model has a listed (default) model, so its 2.4-shape
	// conversion carries an ai-models-list plugin.
	const inputFile = "testdata/file_ai2kong/19-listed-model/input.yaml"

	// Pinning the conversion to 2.2 must keep the 2.4-only plugin out.
	reset(t)
	require.NoError(t, aiSyncAtVersion(ctx, "2.2", inputFile))

	plugins, err := client.Plugins.ListAll(ctx)
	require.NoError(t, err)

	hasModelList := slices.ContainsFunc(plugins, func(p *kong.Plugin) bool {
		return p.Name != nil && *p.Name == "ai-models-list"
	})
	require.False(t, hasModelList,
		"--min-runtime-version 2.2 must not sync ai-models-list")

	// The default conversion targets the same version as `file ai2kong`
	// (2.4), so it carries ai-models-list -- which only a >= 2.4 gateway
	// can serve.
	reset(t)
	if isAtLeast24 {
		require.NoError(t, aiSync(ctx, inputFile))

		plugins, err = client.Plugins.ListAll(ctx)
		require.NoError(t, err)

		hasModelList = slices.ContainsFunc(plugins, func(p *kong.Plugin) bool {
			return p.Name != nil && *p.Name == "ai-models-list"
		})
		require.True(t, hasModelList,
			"the default conversion (2.4) must sync ai-models-list onto a 2.4 gateway")
	} else {
		// On an older gateway the default conversion fails on the plugin the
		// gateway cannot serve; the run above proves the pin works, so there
		// is nothing more to assert here.
		t.Logf("gateway %s < 2.4: default conversion cannot serve ai-models-list; "+
			"the failure is what the --min-runtime-version warning points at", gatewayVersion)
	}
}
