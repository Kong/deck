package cmd

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/kong/go-database-reconciler/pkg/cprint"
	"github.com/kong/go-database-reconciler/pkg/file"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

const aiTemplatedSourceYAML = `# Commented template must not be evaluated: ${{ env "DECK_COMMENT_UNSET" }}
models:
  - type: model
    display_name: gpt-4o
    name: gpt-4o
    capabilities: [generate]
    formats:
      - type: openai
    targets:
      - name: gpt-4o
        weight: ${{ env "DECK_PRIMARY_WEIGHT" | toInt }}
        provider: ${{ env "DECK_PROVIDER_NAME" }}
        config:
          type: openai
          temperature: ${{ env "DECK_TEMPERATURE" | toFloat }}
    policies: []
    access:
      acls: {allow: [], deny: []}
    config:
      route:
        paths: ['${{ env "DECK_AI_ROUTE_PATH" }}']
      balancer:
        algorithm: round-robin
        slots: 10000
      listed: ${{ env "DECK_MODEL_LISTED" | toBool }}
model_providers:
  - type: openai
    display_name: OpenAI Main
    name: ${{ env "DECK_PROVIDER_NAME" }}
    config:
      auth:
        type: basic
        headers:
          - name: Authorization
            value: 'Bearer ${{ env "DECK_OPENAI_API_KEY" }}'
`

func TestRenderAITemplate(t *testing.T) {
	t.Run("expands env, toInt, toFloat, toBool, indent and preserves comments", func(t *testing.T) {
		t.Setenv("DECK_HOST", "staging.example.com")
		t.Setenv("DECK_PORT", "8443")
		t.Setenv("DECK_RATIO", "0.75")
		t.Setenv("DECK_ENABLED", "true")
		t.Setenv("DECK_CERT", "line1\nline2")

		src := "# keep ${{ env \"DECK_UNSET_COMMENT\" }}\n" +
			"host: ${{ env \"DECK_HOST\" }}\n" +
			"port: ${{ env \"DECK_PORT\" | toInt }}\n" +
			"ratio: ${{ env \"DECK_RATIO\" | toFloat }}\n" +
			"enabled: ${{ env \"DECK_ENABLED\" | toBool }}\n" +
			"cert: |\n" +
			"  ${{ env \"DECK_CERT\" | indent 2 }}\n" +
			"vault: '{vault://env/openai-key}'\n" +
			"other: '{{ literal }}'\n"

		out, secrets, err := renderAITemplate([]byte(src), file.EnvVarsExpand)
		require.NoError(t, err)

		expected := "# keep ${{ env \"DECK_UNSET_COMMENT\" }}\n" +
			"host: staging.example.com\n" +
			"port: 8443\n" +
			"ratio: 0.75\n" +
			"enabled: true\n" +
			"cert: |\n" +
			"  line1\n" +
			"  line2\n" +
			"vault: '{vault://env/openai-key}'\n" +
			"other: '{{ literal }}'\n"
		require.Equal(t, expected, string(out))
		require.Contains(t, secrets, "staging.example.com")
		require.Contains(t, secrets, "line1\nline2")
	})

	t.Run("mock mode validates prefix without requiring env vars", func(t *testing.T) {
		src := `host: ${{ env "DECK_UNSET_HOST" }}
port: ${{ env "DECK_UNSET_PORT" | toInt }}
ratio: ${{ env "DECK_UNSET_RATIO" | toFloat }}
enabled: ${{ env "DECK_UNSET_ENABLED" | toBool }}`

		out, secrets, err := renderAITemplate([]byte(src), file.EnvVarsMock)
		require.NoError(t, err)
		require.Empty(t, secrets)
		require.Equal(t, "host: DECK_UNSET_HOST\nport: 42\nratio: 42\nenabled: false", string(out))
	})

	t.Run("skip mode returns content unchanged", func(t *testing.T) {
		src := `value: '${{ env "DECK_UNSET_SECRET" }}'`
		out, secrets, err := renderAITemplate([]byte(src), file.EnvVarsSkip)
		require.NoError(t, err)
		require.Empty(t, secrets)
		require.Equal(t, src, string(out))
	})

	t.Run("preserves HTML lines starting with hash", func(t *testing.T) {
		src := "body: '<html>\n  #ffffff;\n</html>'"
		out, _, err := renderAITemplate([]byte(src), file.EnvVarsExpand)
		require.NoError(t, err)
		require.Equal(t, src, string(out))
	})

	t.Run("errors on missing prefix, unset variable, malformed syntax, and bad casts", func(t *testing.T) {
		const secretVal = "sk-do-not-print-in-cast-error"
		t.Setenv("DECK_NOT_A_NUMBER", secretVal)

		cases := []struct {
			name        string
			src         string
			wantContain string
			notContain  string
		}{
			{
				name:        "missing DECK_ prefix",
				src:         `key: ${{ env "OPENAI_API_KEY" }}`,
				wantContain: "must be prefixed with 'DECK_'",
			},
			{
				name:        "unset DECK_ variable",
				src:         `key: ${{ env "DECK_DEFINITELY_NOT_SET_XYZ" }}`,
				wantContain: "DECK_DEFINITELY_NOT_SET_XYZ",
			},
			{
				name:        "unclosed template delimiter",
				src:         `key: ${{ env "DECK_NOT_A_NUMBER"`,
				wantContain: "unclosed action",
			},
			{
				name:        "unknown template function",
				src:         `key: ${{ unknownFunc "DECK_NOT_A_NUMBER" }}`,
				wantContain: "unknownFunc",
			},
			{
				name:        "invalid toInt does not leak secret value",
				src:         `weight: ${{ env "DECK_NOT_A_NUMBER" | toInt }}`,
				wantContain: "cannot parse environment variable value as int",
				notContain:  secretVal,
			},
			{
				name:        "invalid toFloat does not leak secret value",
				src:         `temperature: ${{ env "DECK_NOT_A_NUMBER" | toFloat }}`,
				wantContain: "cannot parse environment variable value as float",
				notContain:  secretVal,
			},
			{
				name:        "invalid toBool does not leak secret value",
				src:         `listed: ${{ env "DECK_NOT_A_NUMBER" | toBool }}`,
				wantContain: "cannot parse environment variable value as bool",
				notContain:  secretVal,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := renderAITemplate([]byte(tc.src), file.EnvVarsExpand)
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantContain)
				if tc.notContain != "" {
					require.NotContains(t, err.Error(), tc.notContain)
				}
			})
		}
	})
}

func TestAi2KongTemplatingMultiEnvironment(t *testing.T) {
	disableAnalytics = true
	dir := t.TempDir()

	srcPath := filepath.Join(dir, "ai-gateway.yaml")
	require.NoError(t, os.WriteFile(srcPath, []byte(aiTemplatedSourceYAML), 0o600))

	runEnv := func(t *testing.T, env map[string]string, extraArgs ...string) map[string]any {
		t.Helper()
		for k, v := range env {
			t.Setenv(k, v)
		}
		outPath := filepath.Join(t.TempDir(), "kong.yaml")
		args := append([]string{"--source", srcPath, "--output-file", outPath}, extraArgs...)
		cmd := newAi2KongCmd()
		cmd.SetArgs(args)
		require.NoError(t, cmd.Execute())

		raw, err := os.ReadFile(outPath)
		require.NoError(t, err)
		var doc map[string]any
		require.NoError(t, yaml.Unmarshal(raw, &doc))
		assertHasAITag(t, doc)
		return doc
	}

	devDoc := runEnv(t, map[string]string{
		"DECK_PRIMARY_WEIGHT": "100",
		"DECK_PROVIDER_NAME":  "openai-dev",
		"DECK_TEMPERATURE":    "0.9",
		"DECK_AI_ROUTE_PATH":  "/dev/ai",
		"DECK_MODEL_LISTED":   "false",
		"DECK_OPENAI_API_KEY": "sk-dev-synthetic-key",
	})

	stagingDoc := runEnv(t, map[string]string{
		"DECK_PRIMARY_WEIGHT": "75",
		"DECK_PROVIDER_NAME":  "openai-staging",
		"DECK_TEMPERATURE":    "0.2",
		"DECK_AI_ROUTE_PATH":  "/staging/ai",
		"DECK_MODEL_LISTED":   "false",
		"DECK_OPENAI_API_KEY": "sk-staging-synthetic-key",
	})

	extractRoutePathAndTarget := func(t *testing.T, doc map[string]any) (string, map[string]any) {
		t.Helper()
		services, ok := doc["services"].([]any)
		require.True(t, ok)
		svc := services[0].(map[string]any)
		routes := svc["routes"].([]any)
		paths := routes[0].(map[string]any)["paths"].([]any)
		routePath := paths[0].(string)

		plugins := doc["plugins"].([]any)
		for _, p := range plugins {
			pm := p.(map[string]any)
			if pm["name"] == "ai-proxy-advanced" {
				cfg := pm["config"].(map[string]any)
				targets := cfg["targets"].([]any)
				return routePath, targets[0].(map[string]any)
			}
		}
		t.Fatal("ai-proxy-advanced plugin not found")
		return "", nil
	}

	devPath, devTarget := extractRoutePathAndTarget(t, devDoc)
	require.Equal(t, "/dev/ai/chat/completions", devPath)
	require.InDelta(t, float64(100), devTarget["weight"], 0.001)
	require.Equal(t, "Bearer sk-dev-synthetic-key", devTarget["auth"].(map[string]any)["header_value"])
	require.InDelta(t, 0.9, devTarget["model"].(map[string]any)["options"].(map[string]any)["temperature"], 0.001)

	stagingPath, stagingTarget := extractRoutePathAndTarget(t, stagingDoc)
	require.Equal(t, "/staging/ai/chat/completions", stagingPath)
	require.InDelta(t, float64(75), stagingTarget["weight"], 0.001)
	require.Equal(t, "Bearer sk-staging-synthetic-key", stagingTarget["auth"].(map[string]any)["header_value"])
	require.InDelta(t, 0.2, stagingTarget["model"].(map[string]any)["options"].(map[string]any)["temperature"], 0.001)
}

func TestAi2KongJSONInputTemplatingAndNoExpandFlag(t *testing.T) {
	disableAnalytics = true
	dir := t.TempDir()

	t.Run("JSON source with templates expands cleanly", func(t *testing.T) {
		t.Setenv("DECK_JSON_WEIGHT", "90")
		t.Setenv("DECK_JSON_KEY", "sk-json-synthetic-123")

		jsonSrc := `{
  "models": [
    {
      "type": "model",
      "display_name": "gpt-4o",
      "name": "gpt-4o",
      "capabilities": ["generate"],
      "formats": [{"type": "openai"}],
      "targets": [
        {
          "name": "gpt-4o",
          "weight": ${{ env "DECK_JSON_WEIGHT" | toInt }},
          "provider": "openai-main",
          "config": {"type": "openai", "temperature": 0.5}
        }
      ],
      "config": {
        "route": {"paths": ["/ai"]},
        "listed": false
      }
    }
  ],
  "model_providers": [
    {
      "type": "openai",
      "display_name": "OpenAI Main",
      "name": "openai-main",
      "config": {
        "auth": {
          "type": "basic",
          "headers": [{"name": "Authorization", "value": "Bearer ${{ env "DECK_JSON_KEY" }}"}]
        }
      }
    }
  ]
}`
		srcPath := filepath.Join(dir, "input.json")
		outPath := filepath.Join(dir, "output.json")
		require.NoError(t, os.WriteFile(srcPath, []byte(jsonSrc), 0o600))

		cmd := newAi2KongCmd()
		cmd.SetArgs([]string{"--source", srcPath, "--output-file", outPath, "--format", "json"})
		require.NoError(t, cmd.Execute())

		raw, err := os.ReadFile(outPath)
		require.NoError(t, err)
		require.Contains(t, string(raw), "Bearer sk-json-synthetic-123")
		require.NotContains(t, string(raw), "${{")
	})

	t.Run("--no-expand-env-vars preserves placeholders without requiring env vars", func(t *testing.T) {
		src := strings.Replace(
			aiGatewaySourceYAML,
			`"{vault://env/openai-key}"`,
			`'Bearer ${{ env "DECK_DEFERRED_SECRET_KEY" }}'`,
			1,
		)
		srcPath := filepath.Join(dir, "deferred.yaml")
		outPath := filepath.Join(dir, "deferred-out.yaml")
		require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o600))

		cmd := newAi2KongCmd()
		cmd.SetArgs([]string{"--source", srcPath, "--output-file", outPath, "--no-expand-env-vars"})
		require.NoError(t, cmd.Execute())

		raw, err := os.ReadFile(outPath)
		require.NoError(t, err)
		require.Contains(t, string(raw), `Bearer ${{ env "DECK_DEFERRED_SECRET_KEY" }}`)
	})

	t.Run("missing env var fails conversion and writes no output file", func(t *testing.T) {
		src := strings.Replace(
			aiGatewaySourceYAML,
			`"{vault://env/openai-key}"`,
			`'Bearer ${{ env "DECK_MISSING_OFFLINE_KEY" }}'`,
			1,
		)
		srcPath := filepath.Join(dir, "missing.yaml")
		outPath := filepath.Join(dir, "should-not-exist.yaml")
		require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o600))

		cmd := newAi2KongCmd()
		cmd.SetArgs([]string{"--source", srcPath, "--output-file", outPath})
		err := cmd.Execute()
		require.Error(t, err)
		require.Contains(t, err.Error(), "DECK_MISSING_OFFLINE_KEY")
		_, statErr := os.Stat(outPath)
		require.True(t, os.IsNotExist(statErr), "output file must not be created on template error")
	})
}

func TestConvertAIGatewaySourceDiagnosticsMaskSecrets(t *testing.T) {
	t.Run("YAML unmarshal error masks resolved secret value", func(t *testing.T) {
		const secret = "sk-super-secret-yaml-error-98765"
		t.Setenv("DECK_SECRET_IN_WEIGHT", secret)

		src := strings.Replace(aiGatewaySourceYAML, "weight: 100", `weight: ${{ env "DECK_SECRET_IN_WEIGHT" }}`, 1)
		out, _, err := convertAIGatewaySource([]byte(src), aiGatewayMinRuntimeVersion)
		require.Error(t, err)
		require.Nil(t, out)
		require.NotContains(t, err.Error(), secret)
		require.NotContains(t, err.Error(), secret[:7])
		require.Contains(t, err.Error(), aiMaskedValue)
		require.Contains(t, err.Error(), "line 10:")
	})

	t.Run("conversion warning masks resolved secret value", func(t *testing.T) {
		const secretProvider = "secret-provider-token-55555"
		t.Setenv("DECK_ORPHAN_PROVIDER", secretProvider)

		const orphanTarget = "    targets:\n" +
			"      - name: orphan\n" +
			"        provider: ${{ env \"DECK_ORPHAN_PROVIDER\" }}\n" +
			"        config:\n" +
			"          type: openai\n"
		src := strings.Replace(aiGatewaySourceYAML, "    targets:\n", orphanTarget, 1)

		out, warnings, err := convertAIGatewaySource([]byte(src), aiGatewayMinRuntimeVersion)
		require.NoError(t, err)
		require.NotEmpty(t, out)
		require.Len(t, warnings, 1)
		require.NotContains(t, warnings[0], secretProvider)
		require.Contains(t, warnings[0], aiMaskedValue)
	})

	t.Run("multiline PEM secret is masked in diagnostics", func(t *testing.T) {
		pemSecret := "-----BEGIN PRIVATE KEY-----\n" +
			"MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQCtest\n" +
			"-----END PRIVATE KEY-----"
		masked := maskAISecrets("failed to parse key:\n"+pemSecret+"\nin config", []string{pemSecret})
		require.NotContains(t, masked, "MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQCtest")
		require.Contains(t, masked, aiMaskedValue)
	})

	t.Run("resolved value containing literal template syntax is not double-expanded", func(t *testing.T) {
		const literalTemplate = `Bearer ${{ env "DECK_UNSET_SECOND_ORDER" }}`
		t.Setenv("DECK_LITERAL_HEADER", literalTemplate)

		dir := t.TempDir()
		src := strings.Replace(
			aiGatewaySourceYAML,
			`"{vault://env/openai-key}"`,
			`'${{ env "DECK_LITERAL_HEADER" }}'`,
			1,
		)
		srcPath := filepath.Join(dir, "double.yaml")
		require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o600))

		targetContent, err := buildAiSyncTargetContent([]string{srcPath}, aiGatewayMinRuntimeVersion)
		require.NoError(t, err)
		require.NotNil(t, targetContent)

		var foundHeader string
		for _, p := range targetContent.Plugins {
			if p.Name != nil && *p.Name == "ai-proxy-advanced" {
				targets := p.Config["targets"].([]any)
				auth := targets[0].(map[string]any)["auth"].(map[string]any)
				foundHeader = auth["header_value"].(string)
			}
		}
		require.Equal(t, literalTemplate, foundHeader)
	})

	t.Run("respects minRuntimeVersion when expanding templates", func(t *testing.T) {
		t.Setenv("DECK_KEY_22", "sk-runtime-22-secret")
		src := strings.Replace(
			aiGatewaySourceYAML,
			`"{vault://env/openai-key}"`,
			`'Bearer ${{ env "DECK_KEY_22" }}'`,
			1,
		)
		out, _, err := convertAIGatewaySource([]byte(src), "2.2")
		require.NoError(t, err)
		require.Contains(t, string(out), "Bearer sk-runtime-22-secret")
	})
}

func TestAiSyncValidatesTemplatesBeforeNetwork(t *testing.T) {
	disableAnalytics = true
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	origRootConfig := rootConfig
	t.Cleanup(func() { rootConfig = origRootConfig })
	rootConfig.Address = srv.URL

	dir := t.TempDir()
	cases := []struct {
		name        string
		content     string
		wantContain string
	}{
		{
			name:        "unset env var",
			content:     aiTemplatedSourceYAML,
			wantContain: "present in state file but not set",
		},
		{
			name: "missing DECK_ prefix",
			content: strings.Replace(
				aiGatewaySourceYAML,
				`"{vault://env/openai-key}"`,
				`'Bearer ${{ env "OPENAI_API_KEY" }}'`,
				1,
			),
			wantContain: "must be prefixed with 'DECK_'",
		},
		{
			name: "malformed template syntax",
			content: strings.Replace(
				aiGatewaySourceYAML,
				`"{vault://env/openai-key}"`,
				`Bearer ${{ env "DECK_BROKEN"`,
				1,
			),
			wantContain: "unclosed action",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits.Store(0)
			srcPath := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "_")+".yaml")
			require.NoError(t, os.WriteFile(srcPath, []byte(tc.content), 0o600))

			cmd := newAiSyncCmd()
			cmd.SetArgs([]string{srcPath})
			err := cmd.ExecuteContext(context.Background())
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantContain)
			require.Zero(t, hits.Load(), "ai sync must fail template validation before making any Kong HTTP requests")
		})
	}
}

type mockKongRecord struct {
	Method string
	Path   string
	Body   map[string]any
}

// newMockAIGatewayServer creates a minimal in-memory Kong AI Gateway 2.4 Admin
// API server that records all write requests without requiring Docker or a live
// Kong instance.
func newMockAIGatewayServer(t *testing.T) (*httptest.Server, *[]mockKongRecord, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var records []mockKongRecord
	var idSeq atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Server", "ai-gateway/2.4.0")

		if r.Method == http.MethodGet {
			switch {
			case r.URL.Path == "/":
				_, _ = w.Write([]byte(
					`{"version":"2.4.0","plugins":{"available_on_server":` +
						`{"ai-model-selector":{},"ai-proxy-advanced":{}}}}`,
				))
				return
			case strings.HasPrefix(r.URL.Path, "/schemas/plugins/"):
				_, _ = w.Write([]byte(`{"fields":[{"config":{"type":"record","fields":[]}}]}`))
				return
			case strings.HasPrefix(r.URL.Path, "/schemas/"):
				_, _ = w.Write([]byte(`{"fields":[]}`))
				return
			default:
				_, _ = w.Write([]byte(`{"data":[]}`))
				return
			}
		}

		bodyBytes, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var payload map[string]any
		if len(bodyBytes) > 0 {
			_ = json.Unmarshal(bodyBytes, &payload)
		}
		if payload == nil {
			payload = map[string]any{}
		}
		if _, hasID := payload["id"]; !hasID {
			seq := strconv.FormatInt(idSeq.Add(1), 10)
			payload["id"] = "00000000-0000-4000-8000-" + strings.Repeat("0", 12-len(seq)) + seq
		}

		mu.Lock()
		records = append(records, mockKongRecord{
			Method: r.Method,
			Path:   r.URL.Path,
			Body:   payload,
		})
		mu.Unlock()

		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(payload)
	}))
	t.Cleanup(srv.Close)
	return srv, &records, &mu
}

func TestAiSyncEndToEndWithMockGatewayAndSecretMasking(t *testing.T) {
	disableAnalytics = true
	srv, records, mu := newMockAIGatewayServer(t)

	origRootConfig := rootConfig
	origDumpConfig := dumpConfig
	origNoMask := noMaskValues
	origJSONOut := aiSyncJSONOutput
	origOut := cprint.BluePrintLn
	t.Cleanup(func() {
		rootConfig = origRootConfig
		dumpConfig = origDumpConfig
		noMaskValues = origNoMask
		aiSyncJSONOutput = origJSONOut
		cprint.BluePrintLn = origOut
	})

	rootConfig.Address = srv.URL

	const secretKey = "sk-staging-live-secret-do-not-echo"
	t.Setenv("DECK_PRIMARY_WEIGHT", "80")
	t.Setenv("DECK_PROVIDER_NAME", "openai-staging")
	t.Setenv("DECK_TEMPERATURE", "0.3")
	t.Setenv("DECK_AI_ROUTE_PATH", "/staging/ai")
	t.Setenv("DECK_MODEL_LISTED", "false")
	t.Setenv("DECK_OPENAI_API_KEY", secretKey)

	dir := t.TempDir()
	srcPath := filepath.Join(dir, "ai-staging.yaml")
	require.NoError(t, os.WriteFile(srcPath, []byte(aiTemplatedSourceYAML), 0o600))

	var printed strings.Builder
	cprint.BluePrintLn = func(a ...any) {
		for _, item := range a {
			if s, ok := item.(string); ok {
				printed.WriteString(s)
			}
		}
	}

	cmd := newAiSyncCmd()
	cmd.SetArgs([]string{"--json-output", "--parallelism", "1", srcPath})
	require.NoError(t, cmd.ExecuteContext(context.Background()))
	require.Empty(t, jsonOutput.Errors, "sync should complete with no errors; report=%s", printed.String())

	// 1. Verify Kong Admin API received the resolved secret and environment values.
	mu.Lock()
	snapshot := append([]mockKongRecord(nil), (*records)...)
	mu.Unlock()

	var syncedRoutePath string
	var syncedHeaderValue string
	var syncedWeight float64
	for _, rec := range snapshot {
		if strings.HasPrefix(rec.Path, "/routes") || strings.Contains(rec.Path, "/routes/") {
			if paths, ok := rec.Body["paths"].([]any); ok && len(paths) > 0 {
				syncedRoutePath = paths[0].(string)
			}
		}
		if (strings.HasPrefix(rec.Path, "/plugins") || strings.Contains(rec.Path, "/plugins/")) &&
			rec.Body["name"] == "ai-proxy-advanced" {
			cfg := rec.Body["config"].(map[string]any)
			targets := cfg["targets"].([]any)
			target := targets[0].(map[string]any)
			syncedWeight = target["weight"].(float64)
			syncedHeaderValue = target["auth"].(map[string]any)["header_value"].(string)
		}
	}
	require.Equal(t, "/staging/ai/chat/completions", syncedRoutePath)
	require.Equal(t, "Bearer "+secretKey, syncedHeaderValue)
	require.InDelta(t, float64(80), syncedWeight, 0.001)

	// 2. Verify JSON output masks the resolved DECK_ secret by default.
	jsonReport := printed.String()
	require.NotEmpty(t, jsonReport)
	require.NotContains(t, jsonReport, secretKey)
	require.Contains(t, jsonReport, aiMaskedValue)

	// 3. Verify --no-mask-deck-env-vars-value matches gateway sync opt-out behavior.
	printed.Reset()
	cmdUnmasked := newAiSyncCmd()
	cmdUnmasked.SetArgs([]string{"--json-output", "--parallelism", "1", "--no-mask-deck-env-vars-value", srcPath})
	require.NoError(t, cmdUnmasked.ExecuteContext(context.Background()))
	require.Contains(t, printed.String(), secretKey)
}

func TestAiSyncMultiFileTemplating(t *testing.T) {
	disableAnalytics = true
	dir := t.TempDir()

	t.Setenv("DECK_MULTI_ROUTE", "/multi/ai")
	t.Setenv("DECK_MULTI_KEY", "sk-multi-file-secret")
	t.Setenv("DECK_MULTI_CONSUMER_KEY", "consumer-api-secret-777")

	yamlFile := filepath.Join(dir, "01-models.yaml")
	require.NoError(t, os.WriteFile(yamlFile, []byte(`models:
  - type: model
    display_name: gpt-4o
    name: gpt-4o
    capabilities: [generate]
    formats: [{type: openai}]
    targets:
      - name: gpt-4o
        weight: 100
        provider: openai-main
        config: {type: openai}
    config:
      route:
        paths: ['${{ env "DECK_MULTI_ROUTE" }}']
      listed: false
model_providers:
  - type: openai
    display_name: OpenAI Main
    name: openai-main
    config:
      auth:
        type: basic
        headers:
          - name: Authorization
            value: 'Bearer ${{ env "DECK_MULTI_KEY" }}'
`), 0o600))

	jsonFile := filepath.Join(dir, "02-consumers.json")
	require.NoError(t, os.WriteFile(jsonFile, []byte(`{
  "consumers": [
    {
      "name": "app-client",
      "type": "api-key",
      "credentials": [
        {
          "name": "app-key",
          "type": "api-key",
          "api_key": "${{ env "DECK_MULTI_CONSUMER_KEY" }}"
        }
      ]
    }
  ]
}`), 0o600))

	content, err := buildAiSyncTargetContent([]string{yamlFile, jsonFile}, aiGatewayMinRuntimeVersion)
	require.NoError(t, err)
	require.NotEmpty(t, content.Services)
	require.NotEmpty(t, content.Consumers)
	require.Equal(t, "/multi/ai/chat/completions", *content.Services[0].Routes[0].Paths[0])
	require.Equal(t, "consumer-api-secret-777", *content.Consumers[0].KeyAuths[0].Key)
}
