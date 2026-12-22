//go:build integration

package integration

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/kong/go-database-reconciler/pkg/utils"
	"github.com/kong/go-kong/kong"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Apply_3x(t *testing.T) {
	// setup stage

	tests := []struct {
		name          string
		firstFile     string
		secondFile    string
		expectedState string
		runWhen       string
		version       string
	}{
		{
			name:          "applies multiple of the same entity",
			firstFile:     "testdata/apply/001-same-type/service-01.yaml",
			secondFile:    "testdata/apply/001-same-type/service-02.yaml",
			expectedState: "testdata/apply/001-same-type/expected-state.yaml",
			runWhen:       "kong",
			version:       ">=3.0.0",
		},
		{
			name:          "applies different entity types",
			firstFile:     "testdata/apply/002-different-types/service-01.yaml",
			secondFile:    "testdata/apply/002-different-types/plugin-01.yaml",
			expectedState: "testdata/apply/002-different-types/expected-state.yaml",
			runWhen:       "kong",
			version:       ">=3.0.0",
		},
		{
			name:          "accepts consumer foreign keys",
			firstFile:     "testdata/apply/003-foreign-keys-consumers/consumer-01.yaml",
			secondFile:    "testdata/apply/003-foreign-keys-consumers/plugin-01.yaml",
			expectedState: "testdata/apply/003-foreign-keys-consumers/expected-state.yaml",
			runWhen:       "kong",
			version:       ">=3.0.0",
		},
		{
			name:          "accepts consumer group foreign keys",
			firstFile:     "testdata/apply/004-foreign-keys-consumer-groups/consumer-group-01.yaml",
			secondFile:    "testdata/apply/004-foreign-keys-consumer-groups/consumer-01.yaml",
			expectedState: "testdata/apply/004-foreign-keys-consumer-groups/expected-state.yaml",
			runWhen:       "enterprise",
			version:       ">=3.0.0",
		},
		{
			name:          "accepts service foreign keys",
			firstFile:     "testdata/apply/005-foreign-keys-services/service-01.yaml",
			secondFile:    "testdata/apply/005-foreign-keys-services/plugin-01.yaml",
			expectedState: "testdata/apply/005-foreign-keys-services/expected-state.yaml",
			runWhen:       "kong",
			version:       ">=3.0.0",
		},
		{
			name:          "accepts route foreign keys <3.14.0",
			firstFile:     "testdata/apply/006-foreign-keys-routes/route-01.yaml",
			secondFile:    "testdata/apply/006-foreign-keys-routes/plugin-01.yaml",
			expectedState: "testdata/apply/006-foreign-keys-routes/expected-state.yaml",
			runWhen:       "kong",
			version:       ">=3.0.0 <3.14.0",
		},
		{
			name:          "accepts route foreign keys >=3.14.0",
			firstFile:     "testdata/apply/006-foreign-keys-routes/route-01.yaml",
			secondFile:    "testdata/apply/006-foreign-keys-routes/plugin-01.yaml",
			expectedState: "testdata/apply/006-foreign-keys-routes/expected-state-314.yaml",
			runWhen:       "enterprise",
			version:       ">=3.14.0 <3.16.0",
		},
		{
			name:          "accepts route foreign keys >=3.16.0",
			firstFile:     "testdata/apply/006-foreign-keys-routes/route-01.yaml",
			secondFile:    "testdata/apply/006-foreign-keys-routes/plugin-01.yaml",
			expectedState: "testdata/apply/006-foreign-keys-routes/expected-state-316.yaml",
			runWhen:       "enterprise",
			version:       ">=3.16.0",
		},
		{
			name:          "accepts route updates",
			firstFile:     "testdata/apply/008-update-existing-nested-entity/route-01.yaml",
			secondFile:    "testdata/apply/008-update-existing-nested-entity/route-02.yaml",
			expectedState: "testdata/apply/008-update-existing-nested-entity/route-expected-state.yaml",
			runWhen:       "kong",
			version:       ">=3.0.0",
		},
		{
			name:          "accepts consumer group consumer updates",
			firstFile:     "testdata/apply/008-update-existing-nested-entity/consumer-group-01.yaml",
			secondFile:    "testdata/apply/008-update-existing-nested-entity/consumer-group-02.yaml",
			expectedState: "testdata/apply/008-update-existing-nested-entity/consumer-group-expected-state.yaml",
			runWhen:       "enterprise",
			version:       ">=3.0.0",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runWhen(t, tc.runWhen, tc.version)
			setup(t)
			ctx := context.Background()
			require.NoError(t, apply(ctx, tc.firstFile))
			require.NoError(t, apply(ctx, tc.secondFile))

			out, _ := dump()

			expected, err := readFile(tc.expectedState)
			if err != nil {
				t.Fatalf("failed to read expected state: %v", err)
			}

			assert.Equal(t, expected, out)
		})
	}

	t.Run("updates existing entities", func(t *testing.T) {
		runWhen(t, "kong", ">=3.0.0")
		setup(t)

		err := apply(context.Background(), "testdata/apply/007-update-existing-entity/service-01.yaml")
		require.NoError(t, err, "failed to apply service-01")

		out, err := dump()
		require.NoError(t, err)
		expectedOriginal, err := readFile("testdata/apply/007-update-existing-entity/expected-state-01.yaml")
		require.NoError(t, err, "failed to read expected state")

		assert.Equal(t, expectedOriginal, out)

		err = apply(context.Background(), "testdata/apply/007-update-existing-entity/service-02.yaml")
		require.NoError(t, err, "failed to apply service-02")

		expectedChanged, err := readFile("testdata/apply/007-update-existing-entity/expected-state-02.yaml")
		require.NoError(t, err, "failed to read expected state")

		outChanged, err := dump()
		require.NoError(t, err)
		assert.Equal(t, expectedChanged, outChanged)
	})
}

func Test_Apply_Custom_Entities(t *testing.T) {
	// Check if running against Konnect for dual testing
	isKonnect := os.Getenv("DECK_KONNECT_TOKEN") != ""

	if isKonnect {
		runDualTestWithSkipDefaults(t, "Test_Apply_Custom_Entities",
			testApplyCustomEntitiesImpl)
	} else {
		// For Enterprise: run once
		testApplyCustomEntitiesImpl(t)
	}
}

// test scope:
//   - enterprise: >=3.0.0 (degraphql routes)
//   - enterprise: specific versions for graphql ratelimiting cost decorations
//   - konnect
func testApplyCustomEntitiesImpl(t *testing.T) {
	const gqlRLCostDecoVersions = "=3.4.3.25 || =3.10.0.10 || =3.11.0.9 || =3.12.0.5 || =3.13.0.3 || >=3.14.0.2"

	tests := []struct {
		name                   string
		initialStateFile       string
		targetPartialStateFile string
		enterpriseVersions     string
	}{
		{
			name:                   "degraphql routes",
			initialStateFile:       "testdata/apply/008-custom-entities/initial-state-degraphql-routes.yaml",
			targetPartialStateFile: "testdata/apply/008-custom-entities/partial-update-degraphql-routes.yaml",
			enterpriseVersions:     ">=3.0.0",
		},
		{
			name:                   "graphql ratelimiting cost decorations",
			initialStateFile:       "testdata/apply/008-custom-entities/initial-state-gql-rl-cost-deco.yaml",
			targetPartialStateFile: "testdata/apply/008-custom-entities/partial-update-gql-rl-cost-deco.yaml",
			enterpriseVersions:     gqlRLCostDecoVersions,
		},
		{
			name:                   "multiple graphql ratelimiting cost decorations",
			initialStateFile:       "testdata/apply/008-custom-entities/initial-state-multiple-gql-rl-cost-deco.yaml",
			targetPartialStateFile: "testdata/apply/008-custom-entities/partial-update-multiple-gql-rl-cost-deco.yaml",
			enterpriseVersions:     gqlRLCostDecoVersions,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runWhenEnterpriseOrKonnect(t, tc.enterpriseVersions)
			setup(t)
			ctx := context.Background()
			err := sync(ctx, tc.initialStateFile)
			require.NoError(t, err)

			err = apply(ctx, tc.targetPartialStateFile)
			require.NoError(t, err)
		})
	}
}

// test scope:
//   - >=3.1.0
func Test_Apply_KeysAndKeySets(t *testing.T) {
	runWhen(t, "kong", ">=3.1.0")
	setup(t)

	client, err := getTestClient()
	require.NoError(t, err)
	ctx := context.Background()

	tests := []struct {
		name             string
		initialStateFile string
		updateStateFile  string
		expectedState    utils.KongRawState
	}{
		{
			name:             "keys and key_sets",
			initialStateFile: "testdata/apply/009-keys-and-key_sets/initial.yaml",
			updateStateFile:  "testdata/apply/009-keys-and-key_sets/update.yaml",
			expectedState: utils.KongRawState{
				Keys: []*kong.Key{
					{
						ID:   kong.String("f21a7073-1183-4b1c-bd87-4d5b8b18eeb4"),
						Name: kong.String("foo"),
						KID:  kong.String("vsR8NCNV_1_LB06LqudGa2r-T0y4Z6VQVYue9IQz6A4"),
						Set: &kong.KeySet{
							ID: kong.String("d46b0e15-ffbc-4b15-ad92-09ef67935453"),
						},
						JWK: kong.String("{\"kty\": \"RSA\", \"kid\": \"vsR8NCNV_1_LB06LqudGa2r-T0y4Z6VQVYue9IQz6A4\", \"n\": \"v2KAzzfruqctVHaE9WSCWIg1xAhMwxTIK-i56WNqPtpWBo9AqxcVea8NyVctEjUNq_mix5CklNy3ru7ARh7rBG_LU65fzs4fY_uYalul3QZSnr61Gj-cTUB3Gy4PhA63yXCbYRR3gDy6WR_wfis1MS61j0R_AjgXuVufmmC0F7R9qSWfR8ft0CbQgemEHY3ddKeW7T7fKv1jnRwYAkl5B_xtvxRFIYT-uR9NNftixNpUIW7q8qvOH7D9icXOg4_wIVxTRe5QiRYwEFoUbV1V9bFtu5FLal0vZnLaWwg5tA6enhzBpxJNdrS0v1RcPpyeNP-9r3cUDGmeftwz9v95UQ\", \"e\": \"AQAB\", \"alg\": \"A256GCM\"}"), //nolint:lll
					},
					{
						ID:   kong.String("d7cef208-23c3-46f8-94e8-fa1eddf43f0a"),
						Name: kong.String("baz"),
						KID:  kong.String("IiI4ffge7LZXPztrZVOt26zgRt0EPsWPaxAmwhbJhDQ"),
						Set: &kong.KeySet{
							ID: kong.String("d46b0e15-ffbc-4b15-ad92-09ef67935345"),
						},
						JWK: kong.String("{\n      \"kty\": \"RSA\",\n      \"kid\": \"IiI4ffge7LZXPztrZVOt26zgRt0EPsWPaxAmwhbJhDQ\",\n      \"use\": \"sig\",\n      \"alg\": \"RS256\",\n      \"e\": \"AQAB\",\n      \"n\": \"1Sn1X_y-RUzGna0hR00Wu64ZtY5N5BVzpRIby9wQ5EZVyWL9DRhU5PXqM3Y5gzgUVEQu548qQcMKOfs46PhOQudz-HPbwKWzcJCDUeNQsxdAEhW1uJR0EEV_SGJ-jTuKGqoEQc7bNrmhyXBMIeMkTeE_-ys75iiwvNjYphiOhsokC_vRTf_7TOPTe1UQasgxEVSLlTsen0vtK_FXcpbwdxZt02IysICcX5TcWX_XBuFP4cpwI9AS3M-imc01awc1t7FE5UWp62H5Ro2S5V9YwdxSjf4lX87AxYmawaWAjyO595XLuIXA3qt8-irzbCeglR1-cTB7a4I7_AclDmYrpw\"\n  }"), //nolint:lll
					},
					{
						ID:   kong.String("03ad4618-82bb-4375-b9d1-edeefced868d"),
						Name: kong.String("my-pem-key"),
						KID:  kong.String("my-pem-key"),
						Set: &kong.KeySet{
							ID: kong.String("d46b0e15-ffbc-4b15-ad92-09ef67935345"),
						},
						PEM: &kong.PEM{
							PublicKey:  kong.String("-----BEGIN PUBLIC KEY-----\nMIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAqvxMU4LTcHBYmCuLMhMP\nDWlZdcNRXuJkw26MRjLBxXjnPAyDolmuFFMIqPDlSaJkkzu2tn7m9p8KB90wLiMC\nIbDjseruCO+7EaIRY4d6RdpE+XowCjJu7SbC2CqWBAzKkO7WWAunO3KOsQRk1NEK\nI51CoZ26LPYQvjIGIY2/pPxq0Ydl9dyURqVfmTywni1WeScgdEZXuy9WIcobqBST\n8vV5Q5HJsZNFLR7Fy61+HHfnQiWIYyi6h8QRT+Css9y5KbH7KuN6tnb94UZaOmHl\nYeoHcP/CqviZnQOf5804qcVpPKbsGU8jupTriiJZU3a8f59eHV0ybI4ORXYgDSWd\nFQIDAQAB\n-----END PUBLIC KEY-----"),                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               //nolint:lll
							PrivateKey: kong.String("-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEAqvxMU4LTcHBYmCuLMhMPDWlZdcNRXuJkw26MRjLBxXjnPAyD\nolmuFFMIqPDlSaJkkzu2tn7m9p8KB90wLiMCIbDjseruCO+7EaIRY4d6RdpE+Xow\nCjJu7SbC2CqWBAzKkO7WWAunO3KOsQRk1NEKI51CoZ26LPYQvjIGIY2/pPxq0Ydl\n9dyURqVfmTywni1WeScgdEZXuy9WIcobqBST8vV5Q5HJsZNFLR7Fy61+HHfnQiWI\nYyi6h8QRT+Css9y5KbH7KuN6tnb94UZaOmHlYeoHcP/CqviZnQOf5804qcVpPKbs\nGU8jupTriiJZU3a8f59eHV0ybI4ORXYgDSWdFQIDAQABAoIBAEOOqAGfATe9y+Nj\n4P2J9jqQU15qK65XuQRWm2npCBKj8IkTULdGw7cYD6XgeFedqCtcPpbgkRUERYxR\n4oV4I5F4OJ7FegNh5QHUjRZMIw2Sbgo8Mtr0jkt5MycBvIAhJbAaDep/wDWGz8Y1\nPDmx1lW3/umoTjURjA/5594+CWiABYzuIi4WprWe4pIKqSKOMHnCYVAD243mwJ7y\nvsatO3LRKYfLw74ifCYhWNBHaZwfw+OO2P5Ku0AGhY4StOLCHobJ8/KkkmkTlYzv\nrcF4cVdvpBfdTEQed0oD7u3xfnp3GpNU3wZFsZJRSVXouhroaMC7en4uMc+5yguW\nqrPIoEkCgYEAxm1UllY9rRfGV6884hdBFKDjE825BC1VlqcRIUEB4CpJvUF/6+A3\ngx5c4nKDJAFQMrWpr4jOcq3iLiWnJ73e80b+JpWFODdt16g2KCOINs1j8vf2U6Og\nx+Vo8vHek/Uomz1n5W0oXrJ4VedHl9NYa8r/YrVXd4k4WcaA0TXmMhMCgYEA3Jit\nzrEmrQIrLK66RgXF2RafA5c3atRHWBb5ddnGk0bV90cfsTsaDMDvpy7ZYgojBNpw\n7U6AYzqnPro6cHEginV97BFb6oetMvOWvljUob+tpnYOofgwk2hw7PeChViX7iS9\nujgTygi8ZIc2G0r7xntH+v6WHKp4yNQiCAyfGTcCgYAYKgZMDJKUOrn3wapraiON\nzI36wmnOnWq33v6SCyWcU+oI9yoJ4pNAD3mGRiW8Q8CtfDv+2W0ywAQ0VHeHunKl\nM7cNodXIY8+nnJ+Dwdf7vIV4eEPyKZIR5dkjBNtzLz7TsOWvJdzts1Q+Od0ZGy7A\naccyER1mvDo1jJvxXlv7KwKBgQDDBK9TdUVt2eb1X5sJ4HyiiN8XO44ggX55IAZ1\n64skFJGARH5+HnPPJpo3wLEpfTCsT7lZ8faKwwWr7NNRKJHOFkS2eDo8QqoZy0NP\nEBUa0evgp6oUAuheyQxcUgwver0GKbEZeg30pHh4nxh0VHv1YnOmL3/h48tYMEHN\nv+q/TQKBgQCXQmN8cY2K7UfZJ6BYEdguQZS5XISFbLNkG8wXQX9vFiF8TuSWawDN\nTrRHVDGwoMGWxjZBLCsitA6zwrMLJZs4RuetKHFou7MiDQ69YGdfNRlRvD5QCJDc\nY0ICsYjI7VM89Qj/41WQyRHYHm7E9key3avMGdbYtxdc0Ku4LnD4zg==\n-----END RSA PRIVATE KEY-----"), //nolint:lll
						},
					},
				},
				KeySets: []*kong.KeySet{
					{
						Name: kong.String("bar"),
						ID:   kong.String("d46b0e15-ffbc-4b15-ad92-09ef67935453"),
					},
					{
						Name: kong.String("bar-new"),
						ID:   kong.String("d46b0e15-ffbc-4b15-ad92-09ef67935345"),
					},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			err := sync(ctx, tc.initialStateFile)
			require.NoError(t, err)

			err = apply(ctx, tc.updateStateFile)
			require.NoError(t, err)

			testKongState(t, client, false, false, tc.expectedState, nil)
		})
	}
}

// test scope:
//   - konnect
func Test_Apply_KeysAndKeySets_Konnect(t *testing.T) {
	runDualTestWithSkipDefaults(t, "Test_Apply_KeysAndKeySets_Konnect", testApplyKeysAndKeySetsKonnectImpl)
}

func testApplyKeysAndKeySetsKonnectImpl(t *testing.T) {
	setDefaultKonnectControlPlane(t)
	runWhenKonnect(t)
	setup(t)

	client, err := getTestClient()
	require.NoError(t, err)
	ctx := context.Background()

	tests := []struct {
		name             string
		initialStateFile string
		updateStateFile  string
		expectedState    utils.KongRawState
	}{
		{
			name:             "keys and key_sets",
			initialStateFile: "testdata/apply/009-keys-and-key_sets/initial.yaml",
			updateStateFile:  "testdata/apply/009-keys-and-key_sets/update.yaml",
			expectedState: utils.KongRawState{
				Keys: []*kong.Key{
					{
						ID:   kong.String("f21a7073-1183-4b1c-bd87-4d5b8b18eeb4"),
						Name: kong.String("foo"),
						KID:  kong.String("vsR8NCNV_1_LB06LqudGa2r-T0y4Z6VQVYue9IQz6A4"),
						Set: &kong.KeySet{
							ID: kong.String("d46b0e15-ffbc-4b15-ad92-09ef67935453"),
						},
						JWK: kong.String("{\"kid\":\"vsR8NCNV_1_LB06LqudGa2r-T0y4Z6VQVYue9IQz6A4\",\"kty\":\"RSA\",\"alg\":\"A256GCM\",\"n\":\"v2KAzzfruqctVHaE9WSCWIg1xAhMwxTIK-i56WNqPtpWBo9AqxcVea8NyVctEjUNq_mix5CklNy3ru7ARh7rBG_LU65fzs4fY_uYalul3QZSnr61Gj-cTUB3Gy4PhA63yXCbYRR3gDy6WR_wfis1MS61j0R_AjgXuVufmmC0F7R9qSWfR8ft0CbQgemEHY3ddKeW7T7fKv1jnRwYAkl5B_xtvxRFIYT-uR9NNftixNpUIW7q8qvOH7D9icXOg4_wIVxTRe5QiRYwEFoUbV1V9bFtu5FLal0vZnLaWwg5tA6enhzBpxJNdrS0v1RcPpyeNP-9r3cUDGmeftwz9v95UQ\",\"e\":\"AQAB\"}"), //nolint:lll
					},
					{
						ID:   kong.String("d7cef208-23c3-46f8-94e8-fa1eddf43f0a"),
						Name: kong.String("baz"),
						KID:  kong.String("IiI4ffge7LZXPztrZVOt26zgRt0EPsWPaxAmwhbJhDQ"),
						Set: &kong.KeySet{
							ID: kong.String("d46b0e15-ffbc-4b15-ad92-09ef67935345"),
						},
						JWK: kong.String("{\"kid\":\"IiI4ffge7LZXPztrZVOt26zgRt0EPsWPaxAmwhbJhDQ\",\"kty\":\"RSA\",\"use\":\"sig\",\"alg\":\"RS256\",\"n\":\"1Sn1X_y-RUzGna0hR00Wu64ZtY5N5BVzpRIby9wQ5EZVyWL9DRhU5PXqM3Y5gzgUVEQu548qQcMKOfs46PhOQudz-HPbwKWzcJCDUeNQsxdAEhW1uJR0EEV_SGJ-jTuKGqoEQc7bNrmhyXBMIeMkTeE_-ys75iiwvNjYphiOhsokC_vRTf_7TOPTe1UQasgxEVSLlTsen0vtK_FXcpbwdxZt02IysICcX5TcWX_XBuFP4cpwI9AS3M-imc01awc1t7FE5UWp62H5Ro2S5V9YwdxSjf4lX87AxYmawaWAjyO595XLuIXA3qt8-irzbCeglR1-cTB7a4I7_AclDmYrpw\",\"e\":\"AQAB\"}"), //nolint:lll
					},
					{
						ID:   kong.String("03ad4618-82bb-4375-b9d1-edeefced868d"),
						Name: kong.String("my-pem-key"),
						KID:  kong.String("my-pem-key"),
						Set: &kong.KeySet{
							ID: kong.String("d46b0e15-ffbc-4b15-ad92-09ef67935345"),
						},
						PEM: &kong.PEM{
							PublicKey:  kong.String("-----BEGIN PUBLIC KEY-----\nMIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAqvxMU4LTcHBYmCuLMhMP\nDWlZdcNRXuJkw26MRjLBxXjnPAyDolmuFFMIqPDlSaJkkzu2tn7m9p8KB90wLiMC\nIbDjseruCO+7EaIRY4d6RdpE+XowCjJu7SbC2CqWBAzKkO7WWAunO3KOsQRk1NEK\nI51CoZ26LPYQvjIGIY2/pPxq0Ydl9dyURqVfmTywni1WeScgdEZXuy9WIcobqBST\n8vV5Q5HJsZNFLR7Fy61+HHfnQiWIYyi6h8QRT+Css9y5KbH7KuN6tnb94UZaOmHl\nYeoHcP/CqviZnQOf5804qcVpPKbsGU8jupTriiJZU3a8f59eHV0ybI4ORXYgDSWd\nFQIDAQAB\n-----END PUBLIC KEY-----"),                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               //nolint:lll
							PrivateKey: kong.String("-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEAqvxMU4LTcHBYmCuLMhMPDWlZdcNRXuJkw26MRjLBxXjnPAyD\nolmuFFMIqPDlSaJkkzu2tn7m9p8KB90wLiMCIbDjseruCO+7EaIRY4d6RdpE+Xow\nCjJu7SbC2CqWBAzKkO7WWAunO3KOsQRk1NEKI51CoZ26LPYQvjIGIY2/pPxq0Ydl\n9dyURqVfmTywni1WeScgdEZXuy9WIcobqBST8vV5Q5HJsZNFLR7Fy61+HHfnQiWI\nYyi6h8QRT+Css9y5KbH7KuN6tnb94UZaOmHlYeoHcP/CqviZnQOf5804qcVpPKbs\nGU8jupTriiJZU3a8f59eHV0ybI4ORXYgDSWdFQIDAQABAoIBAEOOqAGfATe9y+Nj\n4P2J9jqQU15qK65XuQRWm2npCBKj8IkTULdGw7cYD6XgeFedqCtcPpbgkRUERYxR\n4oV4I5F4OJ7FegNh5QHUjRZMIw2Sbgo8Mtr0jkt5MycBvIAhJbAaDep/wDWGz8Y1\nPDmx1lW3/umoTjURjA/5594+CWiABYzuIi4WprWe4pIKqSKOMHnCYVAD243mwJ7y\nvsatO3LRKYfLw74ifCYhWNBHaZwfw+OO2P5Ku0AGhY4StOLCHobJ8/KkkmkTlYzv\nrcF4cVdvpBfdTEQed0oD7u3xfnp3GpNU3wZFsZJRSVXouhroaMC7en4uMc+5yguW\nqrPIoEkCgYEAxm1UllY9rRfGV6884hdBFKDjE825BC1VlqcRIUEB4CpJvUF/6+A3\ngx5c4nKDJAFQMrWpr4jOcq3iLiWnJ73e80b+JpWFODdt16g2KCOINs1j8vf2U6Og\nx+Vo8vHek/Uomz1n5W0oXrJ4VedHl9NYa8r/YrVXd4k4WcaA0TXmMhMCgYEA3Jit\nzrEmrQIrLK66RgXF2RafA5c3atRHWBb5ddnGk0bV90cfsTsaDMDvpy7ZYgojBNpw\n7U6AYzqnPro6cHEginV97BFb6oetMvOWvljUob+tpnYOofgwk2hw7PeChViX7iS9\nujgTygi8ZIc2G0r7xntH+v6WHKp4yNQiCAyfGTcCgYAYKgZMDJKUOrn3wapraiON\nzI36wmnOnWq33v6SCyWcU+oI9yoJ4pNAD3mGRiW8Q8CtfDv+2W0ywAQ0VHeHunKl\nM7cNodXIY8+nnJ+Dwdf7vIV4eEPyKZIR5dkjBNtzLz7TsOWvJdzts1Q+Od0ZGy7A\naccyER1mvDo1jJvxXlv7KwKBgQDDBK9TdUVt2eb1X5sJ4HyiiN8XO44ggX55IAZ1\n64skFJGARH5+HnPPJpo3wLEpfTCsT7lZ8faKwwWr7NNRKJHOFkS2eDo8QqoZy0NP\nEBUa0evgp6oUAuheyQxcUgwver0GKbEZeg30pHh4nxh0VHv1YnOmL3/h48tYMEHN\nv+q/TQKBgQCXQmN8cY2K7UfZJ6BYEdguQZS5XISFbLNkG8wXQX9vFiF8TuSWawDN\nTrRHVDGwoMGWxjZBLCsitA6zwrMLJZs4RuetKHFou7MiDQ69YGdfNRlRvD5QCJDc\nY0ICsYjI7VM89Qj/41WQyRHYHm7E9key3avMGdbYtxdc0Ku4LnD4zg==\n-----END RSA PRIVATE KEY-----"), //nolint:lll
						},
					},
				},
				KeySets: []*kong.KeySet{
					{
						Name: kong.String("bar"),
						ID:   kong.String("d46b0e15-ffbc-4b15-ad92-09ef67935453"),
					},
					{
						Name: kong.String("bar-new"),
						ID:   kong.String("d46b0e15-ffbc-4b15-ad92-09ef67935345"),
					},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			err := sync(ctx, tc.initialStateFile)
			require.NoError(t, err)

			err = apply(ctx, tc.updateStateFile)
			require.NoError(t, err)

			testKongState(t, client, true, false, tc.expectedState, nil)
		})
	}
}

// test scope:
//   - konnect
func Test_Apply_NestedEntities_Konnect(t *testing.T) {
	runDualTestWithSkipDefaults(t, "Test_Apply_NestedEntities_Konnect", testApplyNestedEntitiesKonnectImpl)
}

func testApplyNestedEntitiesKonnectImpl(t *testing.T) {
	setDefaultKonnectControlPlane(t)
	runWhenKonnect(t)
	setup(t)

	ctx := context.Background()

	tests := []struct {
		name          string
		firstFile     string
		secondFile    string
		expectedState string
	}{
		{
			name:          "accepts route updates",
			firstFile:     "testdata/apply/008-update-existing-nested-entity/route-01.yaml",
			secondFile:    "testdata/apply/008-update-existing-nested-entity/route-02.yaml",
			expectedState: "testdata/apply/008-update-existing-nested-entity/route-expected-state-konnect.yaml",
		},
		{
			name:          "accepts consumer group consumer updates",
			firstFile:     "testdata/apply/008-update-existing-nested-entity/consumer-group-01.yaml",
			secondFile:    "testdata/apply/008-update-existing-nested-entity/consumer-group-02.yaml",
			expectedState: "testdata/apply/008-update-existing-nested-entity/consumer-group-expected-state-konnect.yaml",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			err := sync(ctx, tc.firstFile)
			require.NoError(t, err)

			err = apply(ctx, tc.secondFile)
			require.NoError(t, err)

			out, _ := dump()

			expected, err := readFile(tc.expectedState)
			if err != nil {
				t.Fatalf("failed to read expected state: %v", err)
			}

			assert.Equal(t, expected, out)
		})
	}
}

// test scope:
//
// - konnect
func Test_Apply_BasicAuth_SkipHash_Konnect(t *testing.T) {
	runDualTestWithSkipDefaults(t, "Test_Apply_BasicAuth_SkipHash_Konnect", testApplyBasicAuthSkipHashKonnectImpl)
}

func testApplyBasicAuthSkipHashKonnectImpl(t *testing.T) {
	setDefaultKonnectControlPlane(t)
	runWhenKonnect(t)
	setup(t)

	client, err := getTestClient()
	require.NoError(t, err)
	ctx := context.Background()

	tests := []struct {
		name          string
		kongFile      string
		updateFile    string
		cmdArgs       []string
		expectedState utils.KongRawState
	}{
		{
			name:     "skip basic auth hash - via flag",
			kongFile: "testdata/sync/047-basic-auth-skip-hash/kong.yaml",
			cmdArgs:  []string{"--skip-hash-for-basic-auth"},
			expectedState: utils.KongRawState{
				Consumers: []*kong.Consumer{
					{
						ID:       kong.String("9efa87d1-0f29-4b8b-bf71-b947ddccf100"),
						Username: kong.String("foo"),
					},
				},
				BasicAuths: []*kong.BasicAuthOptions{
					{
						BasicAuth: kong.BasicAuth{
							Username: kong.String("user1"),
							Password: kong.String("76789880fe1b54caf0875cf1f1fbcfd89202468d"),
							Consumer: &kong.Consumer{
								ID: kong.String("9efa87d1-0f29-4b8b-bf71-b947ddccf100"),
							},
						},
					},
				},
			},
		},
		{
			name:     "skip basic auth hash - via info in config",
			kongFile: "testdata/sync/047-basic-auth-skip-hash/kong-with-info.yaml",
			expectedState: utils.KongRawState{
				Consumers: []*kong.Consumer{
					{
						ID:       kong.String("9efa87d1-0f29-4b8b-bf71-b947ddccf100"),
						Username: kong.String("foo"),
					},
				},
				BasicAuths: []*kong.BasicAuthOptions{
					{
						BasicAuth: kong.BasicAuth{
							Username: kong.String("user1"),
							Password: kong.String("76789880fe1b54caf0875cf1f1fbcfd89202468d"),
							Consumer: &kong.Consumer{
								ID: kong.String("9efa87d1-0f29-4b8b-bf71-b947ddccf100"),
							},
						},
					},
				},
			},
		},
		{
			name:       "update basic auth with skip hash flag",
			kongFile:   "testdata/sync/047-basic-auth-skip-hash/kong.yaml",
			updateFile: "testdata/sync/047-basic-auth-skip-hash/kong-update.yaml",
			cmdArgs:    []string{"--skip-hash-for-basic-auth"},
			expectedState: utils.KongRawState{
				Consumers: []*kong.Consumer{
					{
						ID:       kong.String("9efa87d1-0f29-4b8b-bf71-b947ddccf100"),
						Username: kong.String("foo"),
					},
				},
				BasicAuths: []*kong.BasicAuthOptions{
					{
						BasicAuth: kong.BasicAuth{
							Username: kong.String("user1"),
							Password: kong.String("76789880fe1b54caf0875cf1f1fbcfd89202468d"),
							Consumer: &kong.Consumer{
								ID: kong.String("9efa87d1-0f29-4b8b-bf71-b947ddccf100"),
							},
							Tags: kong.StringSlice("tag1", "tag2"),
						},
					},
				},
			},
		},
		{
			name:       "update basic auth with skip hash in info config",
			kongFile:   "testdata/sync/047-basic-auth-skip-hash/kong-with-info.yaml",
			updateFile: "testdata/sync/047-basic-auth-skip-hash/kong-with-info-update.yaml",
			cmdArgs:    []string{"--skip-hash-for-basic-auth"},
			expectedState: utils.KongRawState{
				Consumers: []*kong.Consumer{
					{
						ID:       kong.String("9efa87d1-0f29-4b8b-bf71-b947ddccf100"),
						Username: kong.String("foo"),
					},
				},
				BasicAuths: []*kong.BasicAuthOptions{
					{
						BasicAuth: kong.BasicAuth{
							Username: kong.String("user1"),
							Password: kong.String("76789880fe1b54caf0875cf1f1fbcfd89202468d"),
							Consumer: &kong.Consumer{
								ID: kong.String("9efa87d1-0f29-4b8b-bf71-b947ddccf100"),
							},
							Tags: kong.StringSlice("tag1", "tag2"),
						},
					},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)

			require.NoError(t, apply(ctx, tc.kongFile, tc.cmdArgs...))

			if tc.updateFile != "" {
				require.NoError(t, apply(ctx, tc.updateFile, tc.cmdArgs...))
			}

			ignoreFields := []cmp.Option{
				cmpopts.IgnoreFields(kong.BasicAuthOptions{}, "ID", "CreatedAt"),
			}
			testKongState(t, client, true, false, tc.expectedState, ignoreFields)
		})
	}
}

func Test_Apply_Consumer_Group_Plugin(t *testing.T) {
	runWhen(t, "enterprise", ">=3.6.0")
	setup(t)
	client, err := getTestClient()
	require.NoError(t, err)
	ctx := t.Context()

	tests := []struct {
		name             string
		initialStateFile string
		updateStateFile  string
		expectedState    utils.KongRawState
		runWhen          func(t *testing.T)
	}{
		{
			name:             "plugin addition to consumer group",
			initialStateFile: "testdata/apply/010-consumer-group-plugins/consumer-group-plugin-initial.yaml",
			updateStateFile:  "testdata/apply/010-consumer-group-plugins/consumer-group-plugin-final.yaml",
			expectedState: utils.KongRawState{
				ConsumerGroups: []*kong.ConsumerGroupObject{
					{
						ConsumerGroup: &kong.ConsumerGroup{
							Name: kong.String("silver"),
						},
					},
				},
				Plugins: []*kong.Plugin{
					{
						Name:         kong.String("ip-restriction"),
						InstanceName: kong.String("default-instance"),
						ConsumerGroup: &kong.ConsumerGroup{
							ID: kong.String("521a90ad-36cb-4e31-a5db-1d979aee40d1"),
						},
						Config: kong.Configuration{
							"allow":   []any{string("10.0.0.0")},
							"deny":    nil,
							"message": nil,
							"status":  nil,
						},
						Enabled:   kong.Bool(true),
						Protocols: kong.StringSlice("grpc", "http", "https", "tcp", "tls", "grpcs"),
					},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			err := sync(ctx, tc.initialStateFile)
			require.NoError(t, err)

			err = apply(ctx, tc.updateStateFile)
			require.NoError(t, err)

			testKongState(t, client, false, false, tc.expectedState, nil)
		})
	}
}

func Test_Apply_KonnectWorkspace(t *testing.T) {
	runWhenKonnect(t)
	setup(t)

	ctx := context.Background()

	tests := []struct {
		name          string
		firstFile     string
		secondFile    string
		expectedState string
		dumpOpts      []string
	}{
		{
			name:          "apply entity into konnect workspace",
			firstFile:     "testdata/apply/011-konnect-workspace/konnect-workspace-initial.yaml",
			secondFile:    "testdata/apply/011-konnect-workspace/konnect-workspace-entity.yaml",
			expectedState: "testdata/apply/011-konnect-workspace/expected-state-entity.yaml",
			dumpOpts:      []string{"--workspace", "test-workspace"},
		},
		{
			name:          "apply and update entity in konnect workspace",
			firstFile:     "testdata/apply/011-konnect-workspace/konnect-workspace-entity.yaml",
			secondFile:    "testdata/apply/011-konnect-workspace/konnect-workspace-entity-updated.yaml",
			expectedState: "testdata/apply/011-konnect-workspace/expected-state-entity-updated.yaml",
			dumpOpts:      []string{"--workspace", "test-workspace"},
		},
		{
			name:          "apply is additive - does not delete existing entities",
			firstFile:     "testdata/apply/011-konnect-workspace/konnect-workspace-existing-entity.yaml",
			secondFile:    "testdata/apply/011-konnect-workspace/konnect-workspace-new-entity.yaml",
			expectedState: "testdata/apply/011-konnect-workspace/expected-state-additive.yaml",
			dumpOpts:      []string{"--workspace", "test-workspace"},
		},
		{
			name:          "apply without _workspace field in state file",
			firstFile:     "testdata/apply/011-konnect-workspace/konnect-workspace-initial.yaml",
			secondFile:    "testdata/apply/011-konnect-workspace/konnect-no-workspace.yaml",
			expectedState: "testdata/apply/011-konnect-workspace/expected-state-no-workspace.yaml",
		},
		{
			name:          "apply multiple entities in a single file",
			firstFile:     "testdata/apply/011-konnect-workspace/konnect-workspace-with-multiple-entities.yaml",
			secondFile:    "testdata/apply/011-konnect-workspace/konnect-workspace-with-multiple-entities-updated.yaml",
			expectedState: "testdata/apply/011-konnect-workspace/expected-state-multiple-entities.yaml",
			dumpOpts:      []string{"--workspace", "test-workspace"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			err := sync(ctx, tc.firstFile)
			require.NoError(t, err)

			err = apply(ctx, tc.secondFile)
			require.NoError(t, err)

			out, _ := dump(tc.dumpOpts...)

			expected, err := readFile(tc.expectedState)
			if err != nil {
				t.Fatalf("failed to read expected state: %v", err)
			}

			assert.Equal(t, expected, out)
		})
	}
}

// test scope:
//   - enterprise >=3.14.0
func Test_Apply_Plugin_Conditional(t *testing.T) {
	runWhen(t, "enterprise", ">=3.14.0")
	setup(t)
	ctx := context.Background()

	client, err := getTestClient()
	require.NoError(t, err)

	kongFile := "testdata/sync/003-create-a-plugin/kong-conditional.yaml"
	require.NoError(t, sync(ctx, kongFile))

	// resync with no error
	require.NoError(t, sync(ctx, kongFile))

	// We are checking for condition here, so config keys and protocols do not matter.
	// They keep changing with versions and are not relevant to what we want to test,
	// so we are ignoring them.
	ignoreFields := []cmp.Option{
		cmpopts.IgnoreFields(kong.Plugin{}, "Config"),
		cmpopts.IgnoreFields(kong.Plugin{}, "Protocols"),
	}

	expectedStatePostSync := utils.KongRawState{
		Plugins: []*kong.Plugin{
			{
				ID:        kong.String("efead952-0a1d-43ec-9794-0ac6abdc7f55"),
				Name:      kong.String("key-auth"),
				Enabled:   kong.Bool(true),
				Condition: kong.String("route.name != \"health\""),
			},
		},
	}

	testKongState(t, client, false, false, expectedStatePostSync, ignoreFields)

	// apply command to change condition
	updatedFile := "testdata/apply/012-plugin-conditional/updated.yaml"
	require.NoError(t, apply(ctx, updatedFile))

	expectedStatePostApply := utils.KongRawState{
		Plugins: []*kong.Plugin{
			{
				ID:        kong.String("efead952-0a1d-43ec-9794-0ac6abdc7f55"),
				Name:      kong.String("key-auth"),
				Enabled:   kong.Bool(true),
				Condition: kong.String("service.name != \"healthcheck-service\""),
			},
		},
	}

	testKongState(t, client, false, false, expectedStatePostApply, ignoreFields)
}

// test scope:
//   - konnect
func Test_Apply_Plugin_Conditional_Konnect(t *testing.T) {
	runDualTestWithSkipDefaults(t, "Test_Apply_Plugin_Conditional_Konnect", testApplyPluginConditionalKonnectImpl)
}

func testApplyPluginConditionalKonnectImpl(t *testing.T) {
	setDefaultKonnectControlPlane(t)
	runWhenKonnect(t)
	setup(t)
	ctx := context.Background()

	client, err := getTestClient()
	require.NoError(t, err)

	kongFile := "testdata/sync/003-create-a-plugin/kong-conditional.yaml"
	require.NoError(t, sync(ctx, kongFile))

	// resync with no error
	require.NoError(t, sync(ctx, kongFile))

	// We are checking for condition here, so config keys and protocols do not matter.
	// They keep changing with versions and are not relevant to what we want to test,
	// so we are ignoring them.
	ignoreFields := []cmp.Option{
		cmpopts.IgnoreFields(kong.Plugin{}, "Config"),
		cmpopts.IgnoreFields(kong.Plugin{}, "Protocols"),
	}

	expectedStatePostSync := utils.KongRawState{
		Plugins: []*kong.Plugin{
			{
				ID:        kong.String("efead952-0a1d-43ec-9794-0ac6abdc7f55"),
				Name:      kong.String("key-auth"),
				Enabled:   kong.Bool(true),
				Condition: kong.String("route.name != \"health\""),
			},
		},
	}

	testKongState(t, client, true, false, expectedStatePostSync, ignoreFields)

	// apply command to change condition
	updatedFile := "testdata/apply/012-plugin-conditional/updated.yaml"
	require.NoError(t, apply(ctx, updatedFile))

	expectedStatePostApply := utils.KongRawState{
		Plugins: []*kong.Plugin{
			{
				ID:        kong.String("efead952-0a1d-43ec-9794-0ac6abdc7f55"),
				Name:      kong.String("key-auth"),
				Enabled:   kong.Bool(true),
				Condition: kong.String("service.name != \"healthcheck-service\""),
			},
		},
	}

	testKongState(t, client, true, false, expectedStatePostApply, ignoreFields)
}

// test scope:
// - enterprise >=3.15.0
func Test_Apply_ClonedPluginDefinitions(t *testing.T) {
	setup(t)

	client, err := getTestClient()
	require.NoError(t, err)
	ctx := t.Context()

	tests := []struct {
		name           string
		pluginDefsFile string
		initialFile    string
		updateFile     string
		expectedState  utils.KongRawState
		ignoreFields   []cmp.Option
		runWhen        string
		version        string
	}{
		{
			name:        "updates cloned plugin definition priority and tags",
			runWhen:     "enterprise",
			version:     ">=3.15.0",
			initialFile: "testdata/apply/013-cloned-plugin-definitions/initial-cpd-only.yaml",
			updateFile:  "testdata/apply/013-cloned-plugin-definitions/update-cpd.yaml",
			expectedState: utils.KongRawState{
				ClonedPluginDefinitions: []*kong.ClonedPluginDefinition{
					{
						Name:     kong.String("new-acl"),
						Ref:      kong.String("acl"),
						Priority: kong.Int(1000),
						Tags:     kong.StringSlice("tag1", "tag2"),
					},
					{
						Name:     kong.String("new-file-log"),
						Ref:      kong.String("file-log"),
						Priority: kong.Int(200),
						Tags:     kong.StringSlice("select-me", "tag1", "tag2", "updated-tag"),
					},
				},
			},
		},
		{
			name:           "updates plugin config linked with cloned definitions",
			runWhen:        "enterprise",
			version:        ">=3.15.0 <3.16.0",
			pluginDefsFile: "testdata/apply/013-cloned-plugin-definitions/initial-cpd-only.yaml",
			initialFile:    "testdata/sync/054-cloned-plugin-definitions/kong.yaml",
			updateFile:     "testdata/apply/013-cloned-plugin-definitions/update-plugin-config.yaml",
			expectedState: utils.KongRawState{
				ClonedPluginDefinitions: []*kong.ClonedPluginDefinition{
					{
						Name:     kong.String("new-acl"),
						Ref:      kong.String("acl"),
						Priority: kong.Int(1000),
						Tags:     kong.StringSlice("tag1", "tag2"),
					},
					{
						Name:     kong.String("new-file-log"),
						Ref:      kong.String("file-log"),
						Priority: kong.Int(100),
						Tags:     kong.StringSlice("select-me", "tag1", "tag2"),
					},
				},
				Plugins: []*kong.Plugin{
					{
						Name:    kong.String("new-acl"),
						Enabled: kong.Bool(true),
						Tags:    kong.StringSlice("plugin-tag1"),
						Config: kong.Configuration{
							"allow":                           []any{"example.com", "example.org"},
							"always_use_authenticated_groups": false,
							"deny":                            nil,
							"hide_groups_header":              true,
							"include_consumer_groups":         false,
						},
					},
					{
						Name:    kong.String("new-file-log"),
						Enabled: kong.Bool(true),
						Tags:    kong.StringSlice("plugin-tag1", "plugin-tag2", "select-me"),
						Config: kong.Configuration{
							"custom_fields_by_lua": nil,
							"path":                 "/tmp/file-updated.log",
							"reopen":               true,
						},
					},
				},
			},
			ignoreFields: []cmp.Option{
				cmpopts.IgnoreFields(kong.Plugin{}, "Protocols"),
			},
		},
		{
			name:           "updates plugin config linked with cloned definitions",
			runWhen:        "enterprise",
			version:        ">=3.16.0",
			pluginDefsFile: "testdata/apply/013-cloned-plugin-definitions/initial-cpd-only.yaml",
			initialFile:    "testdata/sync/054-cloned-plugin-definitions/kong.yaml",
			updateFile:     "testdata/apply/013-cloned-plugin-definitions/update-plugin-config.yaml",
			expectedState: utils.KongRawState{
				ClonedPluginDefinitions: []*kong.ClonedPluginDefinition{
					{
						Name:     kong.String("new-acl"),
						Ref:      kong.String("acl"),
						Priority: kong.Int(1000),
						Tags:     kong.StringSlice("tag1", "tag2"),
					},
					{
						Name:     kong.String("new-file-log"),
						Ref:      kong.String("file-log"),
						Priority: kong.Int(100),
						Tags:     kong.StringSlice("select-me", "tag1", "tag2"),
					},
				},
				Plugins: []*kong.Plugin{
					{
						Name:    kong.String("new-acl"),
						Enabled: kong.Bool(true),
						Tags:    kong.StringSlice("plugin-tag1"),
						Config: kong.Configuration{
							"allow":                           []any{"example.com", "example.org"},
							"allow_when":                      nil,
							"always_use_authenticated_groups": false,
							"deny":                            nil,
							"deny_when":                       nil,
							"hide_groups_header":              true,
							"include_consumer_groups":         false,
						},
					},
					{
						Name:    kong.String("new-file-log"),
						Enabled: kong.Bool(true),
						Tags:    kong.StringSlice("plugin-tag1", "plugin-tag2", "select-me"),
						Config: kong.Configuration{
							"custom_fields_by_lua": nil,
							"path":                 "/tmp/file-updated.log",
							"reopen":               true,
						},
					},
				},
			},
			ignoreFields: []cmp.Option{
				cmpopts.IgnoreFields(kong.Plugin{}, "Protocols"),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runWhen(t, tc.runWhen, tc.version)
			reset(t)
			if tc.pluginDefsFile != "" {
				require.NoError(t, sync(ctx, tc.pluginDefsFile, "--include-plugin-definitions"))
				time.Sleep(pluginDefinitionSyncDelay)
			}
			require.NoError(t, sync(ctx, tc.initialFile, "--include-plugin-definitions"))
			require.NoError(t, apply(ctx, tc.updateFile, "--include-plugin-definitions"))
			testKongState(t, client, false, false, tc.expectedState, tc.ignoreFields)
		})
	}
}

// test scope:
//   - konnect
func Test_Apply_ClonedPluginDefinitions_Konnect(t *testing.T) {
	runDualTestWithSkipDefaults(t, "Test_Apply_ClonedPluginDefinitions_Konnect",
		testApplyClonedPluginDefinitionsKonnectImpl)
}

func testApplyClonedPluginDefinitionsKonnectImpl(t *testing.T) {
	setDefaultKonnectControlPlane(t)
	runWhenKonnect(t)
	setup(t)

	client, err := getTestClient()
	require.NoError(t, err)
	ctx := t.Context()

	tests := []struct {
		name          string
		initialFile   string
		updateFile    string
		expectedState utils.KongRawState
		ignoreFields  []cmp.Option
	}{
		{
			name:        "updates cloned plugin definition priority and tags",
			initialFile: "testdata/apply/013-cloned-plugin-definitions/initial-cpd-only.yaml",
			updateFile:  "testdata/apply/013-cloned-plugin-definitions/update-cpd.yaml",
			expectedState: utils.KongRawState{
				ClonedPluginDefinitions: []*kong.ClonedPluginDefinition{
					{
						Name:     kong.String("new-acl"),
						Ref:      kong.String("acl"),
						Priority: kong.Int(1000),
						Tags:     kong.StringSlice("tag1", "tag2"),
					},
					{
						Name:     kong.String("new-file-log"),
						Ref:      kong.String("file-log"),
						Priority: kong.Int(200),
						Tags:     kong.StringSlice("select-me", "tag1", "tag2", "updated-tag"),
					},
				},
			},
		},
		{
			name:        "updates plugin config linked with cloned definitions",
			initialFile: "testdata/sync/054-cloned-plugin-definitions/kong.yaml",
			updateFile:  "testdata/apply/013-cloned-plugin-definitions/update-plugin-config.yaml",
			expectedState: utils.KongRawState{
				ClonedPluginDefinitions: []*kong.ClonedPluginDefinition{
					{
						Name:     kong.String("new-acl"),
						Ref:      kong.String("acl"),
						Priority: kong.Int(1000),
						Tags:     kong.StringSlice("tag1", "tag2"),
					},
					{
						Name:     kong.String("new-file-log"),
						Ref:      kong.String("file-log"),
						Priority: kong.Int(100),
						Tags:     kong.StringSlice("select-me", "tag1", "tag2"),
					},
				},
				Plugins: []*kong.Plugin{
					{
						Name:    kong.String("new-acl"),
						Enabled: kong.Bool(true),
						Tags:    kong.StringSlice("plugin-tag1"),
						Config: kong.Configuration{
							"allow":              []any{"example.com", "example.org"},
							"hide_groups_header": true,
						},
					},
					{
						Name:    kong.String("new-file-log"),
						Enabled: kong.Bool(true),
						Tags:    kong.StringSlice("plugin-tag1", "plugin-tag2", "select-me"),
						Config: kong.Configuration{
							"path":   "/tmp/file-updated.log",
							"reopen": true,
						},
					},
				},
			},
			ignoreFields: []cmp.Option{
				cmpopts.IgnoreFields(kong.Plugin{}, "Protocols"),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			// In skip-defaults mode, deck fetches plugin schemas from Konnect to
			// remove defaults. Cloned plugin schemas are unavailable until their
			// definitions are synced, so register CPDs first before any sync that
			// includes plugin instances.
			cpdOnlyFile := "testdata/apply/013-cloned-plugin-definitions/initial-cpd-only.yaml"
			require.NoError(t, sync(ctx, cpdOnlyFile, "--include-plugin-definitions"))
			time.Sleep(pluginDefinitionSyncDelay)

			require.NoError(t, sync(ctx, tc.initialFile, "--include-plugin-definitions"))
			require.NoError(t, apply(ctx, tc.updateFile, "--include-plugin-definitions"))
			testKongState(t, client, true, false, tc.expectedState, tc.ignoreFields)
		})
	}
}

func Test_Apply_CustomPluginDefinitions(t *testing.T) {
	runWhen(t, "enterprise", ">=3.15.0")
	setup(t)

	client, err := getTestClient()
	require.NoError(t, err)
	ctx := t.Context()

	const cpdTestdata = "testdata/custom-plugin-definitions"
	setHeaderHandler := mustReadFile(t, cpdTestdata+"/set-header.handler.lua")
	setHeaderSchema := mustReadFile(t, cpdTestdata+"/set-header.schema.lua")
	colDblessHandler := mustReadFile(t, cpdTestdata+"/col-dbless.handler.lua")
	colDblessSchema := mustReadFile(t, cpdTestdata+"/col-dbless.schema.lua")

	tests := []struct {
		name           string
		pluginDefsFile string
		initialFile    string
		updateFile     string
		expectedState  utils.KongRawState
		ignoreFields   []cmp.Option
	}{
		{
			name:        "updates custom plugin definition tags",
			initialFile: "testdata/apply/014-custom-plugin-definitions/initial-cpd-only.yaml",
			updateFile:  "testdata/apply/014-custom-plugin-definitions/update-cpd.yaml",
			expectedState: utils.KongRawState{
				CustomPluginDefinitions: []*kong.CustomPluginDefinition{
					{
						Name:    kong.String("col-dbless"),
						Handler: kong.String(colDblessHandler),
						Schema:  kong.String(colDblessSchema),
						Tags:    kong.StringSlice("tag1", "tag2"),
					},
					{
						Name:    kong.String("set-header"),
						Handler: kong.String(setHeaderHandler),
						Schema:  kong.String(setHeaderSchema),
						Tags:    kong.StringSlice("select-me", "tag1", "tag2", "updated-tag"),
					},
				},
			},
		},
		{
			name:           "updates plugin config linked with custom plugin definitions",
			pluginDefsFile: "testdata/apply/014-custom-plugin-definitions/initial-cpd-only.yaml",
			initialFile:    "testdata/sync/055-custom-plugin-definitions/kong.yaml",
			updateFile:     "testdata/apply/014-custom-plugin-definitions/update-plugin-config.yaml",
			expectedState: utils.KongRawState{
				CustomPluginDefinitions: []*kong.CustomPluginDefinition{
					{
						Name:    kong.String("col-dbless"),
						Handler: kong.String(colDblessHandler),
						Schema:  kong.String(colDblessSchema),
						Tags:    kong.StringSlice("tag1", "tag2"),
					},
					{
						Name:    kong.String("set-header"),
						Handler: kong.String(setHeaderHandler),
						Schema:  kong.String(setHeaderSchema),
						Tags:    kong.StringSlice("select-me", "tag1", "tag2"),
					},
				},
				Plugins: []*kong.Plugin{
					{
						Name:    kong.String("set-header"),
						Enabled: kong.Bool(true),
						Tags:    kong.StringSlice("plugin-tag1", "plugin-tag2", "select-me"),
						Config: kong.Configuration{
							"name":  string("X-Custom-Header"),
							"value": string("updated-world"),
						},
					},
				},
			},
			ignoreFields: []cmp.Option{
				cmpopts.IgnoreFields(kong.Plugin{}, "Protocols"),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			if tc.pluginDefsFile != "" {
				require.NoError(t, sync(ctx, tc.pluginDefsFile, "--include-plugin-definitions"))
				time.Sleep(pluginDefinitionSyncDelay)
			}
			require.NoError(t, sync(ctx, tc.initialFile, "--include-plugin-definitions"))
			require.NoError(t, apply(ctx, tc.updateFile, "--include-plugin-definitions"))
			testKongState(t, client, false, false, tc.expectedState, tc.ignoreFields)
		})
	}
}

// test scope:
//   - konnect
func Test_Apply_CustomPluginDefinitions_Konnect(t *testing.T) {
	runDualTestWithSkipDefaults(t, "Test_Apply_CustomPluginDefinitions_Konnect",
		testApplyCustomPluginDefinitionsKonnectImpl)
}

func testApplyCustomPluginDefinitionsKonnectImpl(t *testing.T) {
	setDefaultKonnectControlPlane(t)
	runWhenKonnect(t)
	setup(t)

	client, err := getTestClient()
	require.NoError(t, err)
	ctx := t.Context()

	const cpdTestdata = "testdata/custom-plugin-definitions"
	setHeaderHandler := mustReadFile(t, cpdTestdata+"/set-header.handler.lua")
	setHeaderSchema := mustReadFile(t, cpdTestdata+"/set-header.schema.lua")
	colDblessHandler := mustReadFile(t, cpdTestdata+"/col-dbless.handler.lua")
	colDblessSchema := mustReadFile(t, cpdTestdata+"/col-dbless.schema.lua")

	tests := []struct {
		name          string
		initialFile   string
		updateFile    string
		expectedState utils.KongRawState
		ignoreFields  []cmp.Option
	}{
		{
			name:        "updates custom plugin definition tags",
			initialFile: "testdata/apply/014-custom-plugin-definitions/initial-cpd-only.yaml",
			updateFile:  "testdata/apply/014-custom-plugin-definitions/update-cpd.yaml",
			expectedState: utils.KongRawState{
				CustomPluginDefinitions: []*kong.CustomPluginDefinition{
					{
						Name:    kong.String("col-dbless"),
						Handler: kong.String(colDblessHandler),
						Schema:  kong.String(colDblessSchema),
						Tags:    kong.StringSlice("tag1", "tag2"),
					},
					{
						Name:    kong.String("set-header"),
						Handler: kong.String(setHeaderHandler),
						Schema:  kong.String(setHeaderSchema),
						Tags:    kong.StringSlice("select-me", "tag1", "tag2", "updated-tag"),
					},
				},
			},
		},
		{
			name:        "updates plugin config linked with custom plugin definitions",
			initialFile: "testdata/sync/055-custom-plugin-definitions/kong.yaml",
			updateFile:  "testdata/apply/014-custom-plugin-definitions/update-plugin-config.yaml",
			expectedState: utils.KongRawState{
				CustomPluginDefinitions: []*kong.CustomPluginDefinition{
					{
						Name:    kong.String("col-dbless"),
						Handler: kong.String(colDblessHandler),
						Schema:  kong.String(colDblessSchema),
						Tags:    kong.StringSlice("tag1", "tag2"),
					},
					{
						Name:    kong.String("set-header"),
						Handler: kong.String(setHeaderHandler),
						Schema:  kong.String(setHeaderSchema),
						Tags:    kong.StringSlice("select-me", "tag1", "tag2"),
					},
				},
				Plugins: []*kong.Plugin{
					{
						Name:    kong.String("set-header"),
						Enabled: kong.Bool(true),
						Tags:    kong.StringSlice("plugin-tag1", "plugin-tag2", "select-me"),
						Config: kong.Configuration{
							"name":  string("X-Custom-Header"),
							"value": string("updated-world"),
						},
					},
				},
			},
			ignoreFields: []cmp.Option{
				cmpopts.IgnoreFields(kong.Plugin{}, "Protocols"),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			// In skip-defaults mode, deck fetches plugin schemas from Konnect to
			// remove defaults. Custom plugin schemas are unavailable until their
			// definitions are synced, so register CPDs first before any sync that
			// includes plugin instances.
			cpdOnlyFile := "testdata/apply/014-custom-plugin-definitions/initial-cpd-only.yaml"
			require.NoError(t, sync(ctx, cpdOnlyFile, "--include-plugin-definitions"))
			time.Sleep(pluginDefinitionSyncDelay)
			require.NoError(t, sync(ctx, tc.initialFile, "--include-plugin-definitions"))
			require.NoError(t, apply(ctx, tc.updateFile, "--include-plugin-definitions"))
			testKongState(t, client, true, false, tc.expectedState, tc.ignoreFields)
		})
	}
}

func Test_Apply_Plugin_Expressions(t *testing.T) {
	runWhen(t, "enterprise", ">=3.16.0")
	setup(t)
	ctx := context.Background()

	client, err := getTestClient()
	require.NoError(t, err)

	kongFile := "testdata/sync/003-create-a-plugin/kong-expressions.yaml"
	require.NoError(t, sync(ctx, kongFile))

	require.NoError(t, sync(ctx, kongFile))

	ignoreFields := []cmp.Option{
		cmpopts.IgnoreFields(kong.Plugin{}, "Config"),
		cmpopts.IgnoreFields(kong.Plugin{}, "Protocols"),
	}

	expectedStatePostSync := utils.KongRawState{
		Plugins: []*kong.Plugin{
			{
				ID:      kong.String("6f5c0bb0-8e5c-4d3e-9d5b-1c1f2f0a9a11"),
				Name:    kong.String("rate-limiting-advanced"),
				Enabled: kong.Bool(true),
				Expressions: kong.PluginExpressions{
					"custom_key": nil,
					"limit":      []any{"5*10"},
				},
			},
			{
				ID:      kong.String("8f2c4a6e-1b3d-4e5f-9a7b-0c1d2e3f4a5b"),
				Name:    kong.String("rate-limiting"),
				Enabled: kong.Bool(true),
				Expressions: kong.PluginExpressions{
					"custom_key": nil,
					"second":     nil,
					"minute":     `consumer.username == "vip" ? 1000 : 10`,
					"hour":       nil,
					"day":        `consumer.username == "vip" ? 10000 : 1000`,
					"month":      nil,
					"year":       nil,
				},
			},
		},
	}

	testKongState(t, client, false, false, expectedStatePostSync, ignoreFields)

	updatedFile := "testdata/apply/015-plugin-expressions/updated.yaml"
	require.NoError(t, apply(ctx, updatedFile))

	expectedStatePostApply := utils.KongRawState{
		Plugins: []*kong.Plugin{
			{
				ID:      kong.String("6f5c0bb0-8e5c-4d3e-9d5b-1c1f2f0a9a11"),
				Name:    kong.String("rate-limiting-advanced"),
				Enabled: kong.Bool(true),
				Expressions: kong.PluginExpressions{
					"custom_key": nil,
					"limit":      []any{"7*10"},
				},
			},
			{
				ID:      kong.String("8f2c4a6e-1b3d-4e5f-9a7b-0c1d2e3f4a5b"),
				Name:    kong.String("rate-limiting"),
				Enabled: kong.Bool(true),
				Expressions: kong.PluginExpressions{
					"custom_key": nil,
					"second":     nil,
					"minute":     `consumer.username == "vip" ? 20 : 5`,
					"hour":       nil,
					"day":        `consumer.username == "vip" ? 20000 : 5000`,
					"month":      nil,
					"year":       nil,
				},
			},
		},
	}

	testKongState(t, client, false, false, expectedStatePostApply, ignoreFields)
}

func Test_Apply_Plugin_Expressions_Konnect(t *testing.T) {
	runDualTestWithSkipDefaults(t, "Test_Apply_Plugin_Expressions_Konnect", testApplyPluginExpressionsKonnectImpl)
}

func testApplyPluginExpressionsKonnectImpl(t *testing.T) {
	setDefaultKonnectControlPlane(t)
	runWhenKonnect(t)
	setup(t)
	ctx := context.Background()

	client, err := getTestClient()
	require.NoError(t, err)

	kongFile := "testdata/sync/003-create-a-plugin/kong-expressions.yaml"
	require.NoError(t, sync(ctx, kongFile))

	require.NoError(t, sync(ctx, kongFile))

	ignoreFields := []cmp.Option{
		cmpopts.IgnoreFields(kong.Plugin{}, "Config"),
		cmpopts.IgnoreFields(kong.Plugin{}, "Protocols"),
	}

	expectedStatePostSync := utils.KongRawState{
		Plugins: []*kong.Plugin{
			{
				ID:      kong.String("6f5c0bb0-8e5c-4d3e-9d5b-1c1f2f0a9a11"),
				Name:    kong.String("rate-limiting-advanced"),
				Enabled: kong.Bool(true),
				Expressions: kong.PluginExpressions{
					"custom_key": nil,
					"limit":      []any{"5*10"},
				},
			},
			{
				ID:      kong.String("8f2c4a6e-1b3d-4e5f-9a7b-0c1d2e3f4a5b"),
				Name:    kong.String("rate-limiting"),
				Enabled: kong.Bool(true),
				Expressions: kong.PluginExpressions{
					"custom_key": nil,
					"second":     nil,
					"minute":     `consumer.username == "vip" ? 1000 : 10`,
					"hour":       nil,
					"day":        `consumer.username == "vip" ? 10000 : 1000`,
					"month":      nil,
					"year":       nil,
				},
			},
		},
	}

	testKongState(t, client, true, false, expectedStatePostSync, ignoreFields)

	updatedFile := "testdata/apply/015-plugin-expressions/updated.yaml"
	require.NoError(t, apply(ctx, updatedFile))

	expectedStatePostApply := utils.KongRawState{
		Plugins: []*kong.Plugin{
			{
				ID:      kong.String("6f5c0bb0-8e5c-4d3e-9d5b-1c1f2f0a9a11"),
				Name:    kong.String("rate-limiting-advanced"),
				Enabled: kong.Bool(true),
				Expressions: kong.PluginExpressions{
					"custom_key": nil,
					"limit":      []any{"7*10"},
				},
			},
			{
				ID:      kong.String("8f2c4a6e-1b3d-4e5f-9a7b-0c1d2e3f4a5b"),
				Name:    kong.String("rate-limiting"),
				Enabled: kong.Bool(true),
				Expressions: kong.PluginExpressions{
					"custom_key": nil,
					"second":     nil,
					"minute":     `consumer.username == "vip" ? 20 : 5`,
					"hour":       nil,
					"day":        `consumer.username == "vip" ? 20000 : 5000`,
					"month":      nil,
					"year":       nil,
				},
			},
		},
	}

	testKongState(t, client, true, false, expectedStatePostApply, ignoreFields)
}

func Test_Apply_Features_317x(t *testing.T) {
	runWhenEnterpriseOrKonnect(t, ">=3.17.0")
	setup(t)
	ctx := context.Background()
	client, err := getTestClient()
	require.NoError(t, err)
	isKonnect := os.Getenv("DECK_KONNECT_TOKEN") != ""

	initial := "testdata/sync/059-3.17-features/initial.yaml"
	updated := "testdata/sync/059-3.17-features/updated.yaml"

	// the gateway fills these fields with defaults
	ignoreFields := []cmp.Option{
		cmpopts.IgnoreFields(kong.Plugin{}, "Config", "Protocols"),
		cmpopts.IgnoreFields(kong.Service{},
			"ConnectTimeout", "Enabled", "ReadTimeout", "Retries", "WriteTimeout"),
	}
	expectedPlugins := []*kong.Plugin{
		{
			ID:      kong.String("4c2b8e10-7d3a-4f6b-9e21-5a8d0c3b1f01"),
			Name:    kong.String("analytics-dimensions"),
			Enabled: kong.Bool(true),
		},
		{
			ID:      kong.String("4c2b8e10-7d3a-4f6b-9e21-5a8d0c3b1f02"),
			Name:    kong.String("hmac-signature-validator"),
			Enabled: kong.Bool(true),
		},
		{
			ID:      kong.String("4c2b8e10-7d3a-4f6b-9e21-5a8d0c3b1f03"),
			Name:    kong.String("kong-circuit-breaker"),
			Enabled: kong.Bool(true),
		},
	}

	// create
	require.NoError(t, apply(ctx, initial))
	testKongState(t, client, isKonnect, false, utils.KongRawState{
		Services: []*kong.Service{
			{
				ID:          kong.String("9a1f7c52-3b0e-4d57-8f0a-2b6f3c1d7e01"),
				Name:        kong.String("svc-http-version"),
				Protocol:    kong.String("http"),
				Host:        kong.String("mockbin.org"),
				Port:        kong.Int(80),
				HTTPVersion: kong.String("2"),
			},
		},
		Plugins: expectedPlugins,
	}, ignoreFields)

	// the 3.17 plugin configs land in the gateway
	analytics, err := client.Plugins.Get(ctx, kong.String("4c2b8e10-7d3a-4f6b-9e21-5a8d0c3b1f01"))
	require.NoError(t, err)
	dims, ok := analytics.Config["dimensions"].([]any)
	require.True(t, ok)
	require.Len(t, dims, 1)
	assert.Equal(t, "team", dims[0].(map[string]any)["name"])
	hmac, err := client.Plugins.Get(ctx, kong.String("4c2b8e10-7d3a-4f6b-9e21-5a8d0c3b1f02"))
	require.NoError(t, err)
	assert.Equal(t, "hmac-sha256", hmac.Config["algorithm"])
	cb, err := client.Plugins.Get(ctx, kong.String("4c2b8e10-7d3a-4f6b-9e21-5a8d0c3b1f03"))
	require.NoError(t, err)
	policy, ok := cb.Config["policy_circuit"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, true, policy["enabled"])

	// idempotent
	require.NoError(t, apply(ctx, initial))
	out, err := diff(initial)
	require.NoError(t, err)
	assert.Equal(t, emptyOutput, out)

	// update: http_version removed, plugins reconfigured
	require.NoError(t, apply(ctx, updated))
	testKongState(t, client, isKonnect, false, utils.KongRawState{
		Services: []*kong.Service{
			{
				ID:       kong.String("9a1f7c52-3b0e-4d57-8f0a-2b6f3c1d7e01"),
				Name:     kong.String("svc-http-version"),
				Protocol: kong.String("http"),
				Host:     kong.String("mockbin.org"),
				Port:     kong.Int(80),
				Path:     kong.String("/updated"),
			},
		},
		Plugins: expectedPlugins,
	}, ignoreFields)

	analytics, err = client.Plugins.Get(ctx, kong.String("4c2b8e10-7d3a-4f6b-9e21-5a8d0c3b1f01"))
	require.NoError(t, err)
	dims, ok = analytics.Config["dimensions"].([]any)
	require.True(t, ok)
	require.Len(t, dims, 1)
	assert.Equal(t, "tier", dims[0].(map[string]any)["name"])
	hmac, err = client.Plugins.Get(ctx, kong.String("4c2b8e10-7d3a-4f6b-9e21-5a8d0c3b1f02"))
	require.NoError(t, err)
	assert.Equal(t, "hmac-sha512", hmac.Config["algorithm"])
	cb, err = client.Plugins.Get(ctx, kong.String("4c2b8e10-7d3a-4f6b-9e21-5a8d0c3b1f03"))
	require.NoError(t, err)
	policy, ok = cb.Config["policy_circuit"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, true, policy["enabled"])
	assert.EqualValues(t, 5, policy["max_failures"])

	// idempotent
	require.NoError(t, apply(ctx, updated))
	out, err = diff(updated)
	require.NoError(t, err)
	assert.Equal(t, emptyOutput, out)
}
