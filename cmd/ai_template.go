package cmd

import (
	"bytes"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/template"

	"github.com/kong/go-database-reconciler/pkg/file"
)

const (
	aiEnvVarPrefix = "DECK_"
	aiMaskedValue  = "[masked]"
)

var (
	aiTemplateExprPattern      = regexp.MustCompile(`\$\{\{[^}]*\}\}`)
	yamlTruncatedScalarPattern = regexp.MustCompile("`([^`]{4,})\\.\\.\\.`")

	// nonSecretAIDeckVars mirrors go-database-reconciler/pkg/diff's allowlist
	// of DECK_ CLI configuration variables that are not treated as secrets.
	nonSecretAIDeckVars = map[string]bool{
		"DECK_ANALYTICS":                  true,
		"DECK_SKIP_DEFAULTS_FILL":         true,
		"DECK_SKIP_CA_VERIFICATION":       true,
		"DECK_KONNECT_ADDR":               true,
		"DECK_KONG_ADDR":                  true,
		"DECK_FORMAT":                     true,
		"DECK_KONNECT_RUNTIME_GROUP_NAME": true,
		"DECK_KONNECT_CONTROL_PLANE_NAME": true,
		"DECK_CA_CERT_FILE":               true,
		"DECK_TLS_CLIENT_CERT_FILE":       true,
		"DECK_TLS_CLIENT_KEY_FILE":        true,
		"DECK_TLS_SERVER_NAME":            true,
		"DECK_TIMEOUT":                    true,
	}
)

// renderAITemplate renders decK environment variable templates (${{ ... }}) in
// an AI Gateway configuration document before it is parsed by ai-deck-converter.
//
// It mirrors go-database-reconciler/pkg/file.renderTemplate (which is currently
// unexported): same delimiters (${{ / }}), DECK_ prefix enforcement, template
// functions (env, toBool, toInt, toFloat, indent), YAML comment preservation,
// and RenderEnvVarsMode handling.
//
// In EnvVarsExpand mode it also returns the unique non-empty resolved values of
// sensitive DECK_ variables so downstream conversion errors and warnings can
// redact them before printing diagnostics.
func renderAITemplate(content []byte, mode file.RenderEnvVarsMode) ([]byte, []string, error) {
	switch mode {
	case file.EnvVarsSkip:
		return content, nil, nil
	case file.EnvVarsMock, file.EnvVarsExpand:
		// Handled below.
	default:
		return nil, nil, fmt.Errorf("unsupported environment variable rendering mode: %d", mode)
	}

	resolvedSet := map[string]struct{}{}
	var resolvedSecrets []string

	var templateFuncs template.FuncMap
	if mode == file.EnvVarsMock {
		templateFuncs = template.FuncMap{
			"env":     aiGetPrefixedEnvVarMocked,
			"toBool":  aiToBoolMocked,
			"toInt":   aiToIntMocked,
			"toFloat": aiToFloatMocked,
			"indent":  aiIndent,
		}
	} else {
		templateFuncs = template.FuncMap{
			"env": func(key string) (string, error) {
				val, err := aiGetPrefixedEnvVar(key)
				if err != nil {
					return "", err
				}
				if val != "" && !nonSecretAIDeckVars[key] {
					if _, seen := resolvedSet[val]; !seen {
						resolvedSet[val] = struct{}{}
						resolvedSecrets = append(resolvedSecrets, val)
					}
				}
				return val, nil
			},
			"toBool":  aiToBool,
			"toInt":   aiToInt,
			"toFloat": aiToFloat,
			"indent":  aiIndent,
		}
	}

	// On lines that start with '#' (YAML comments), replace template
	// expressions with unique placeholders so the template engine does not
	// attempt to evaluate them. After rendering, restore the originals.
	placeholders := map[string]string{}
	counter := 0
	lines := strings.Split(string(content), "\n")
	var prepared bytes.Buffer
	prepared.Grow(len(content))
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			line = aiTemplateExprPattern.ReplaceAllStringFunc(line, func(match string) string {
				ph := fmt.Sprintf("__NO_MATCH__%d__", counter)
				placeholders[ph] = match
				counter++
				return ph
			})
		}
		prepared.WriteString(line)
		if i < len(lines)-1 {
			prepared.WriteByte('\n')
		}
	}

	tmpl, err := template.New("state").Funcs(templateFuncs).Delims("${{", "}}").Parse(prepared.String())
	if err != nil {
		return nil, nil, err
	}

	var rendered bytes.Buffer
	if err := tmpl.Execute(&rendered, nil); err != nil {
		return nil, nil, err
	}

	result := rendered.String()
	for ph, orig := range placeholders {
		result = strings.ReplaceAll(result, ph, orig)
	}

	return []byte(result), resolvedSecrets, nil
}

func aiGetPrefixedEnvVar(key string) (string, error) {
	if !strings.HasPrefix(key, aiEnvVarPrefix) {
		return "", fmt.Errorf("environment variables in the state file must "+
			"be prefixed with '%s', found: '%s'", aiEnvVarPrefix, key)
	}
	value, exists := os.LookupEnv(key)
	if !exists {
		return "", fmt.Errorf("environment variable '%s' present in state file but not set", key)
	}
	return value, nil
}

func aiGetPrefixedEnvVarMocked(key string) (string, error) {
	if !strings.HasPrefix(key, aiEnvVarPrefix) {
		return "", fmt.Errorf("environment variables in the state file must "+
			"be prefixed with '%s', found: '%s'", aiEnvVarPrefix, key)
	}
	return key, nil
}

func aiToBool(v string) (bool, error) {
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return false, errors.New("cannot parse environment variable value as bool")
	}
	return parsed, nil
}

func aiToBoolMocked(_ string) (bool, error) {
	return false, nil
}

func aiToInt(v string) (int, error) {
	parsed, err := strconv.Atoi(v)
	if err != nil {
		return 0, errors.New("cannot parse environment variable value as int")
	}
	return parsed, nil
}

func aiToIntMocked(_ string) (int, error) {
	return 42, nil
}

func aiToFloat(v string) (float64, error) {
	parsed, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, errors.New("cannot parse environment variable value as float")
	}
	return parsed, nil
}

func aiToFloatMocked(_ string) (float64, error) {
	return 42, nil
}

func aiIndent(spaces int, v string) string {
	pad := strings.Repeat(" ", spaces)
	return strings.ReplaceAll(v, "\n", "\n"+pad)
}

// maskAISecrets redacts resolved DECK_ secret values from diagnostic strings
// (conversion errors and warnings) so resolved credentials are never echoed.
func maskAISecrets(text string, secrets []string) string {
	if text == "" || len(secrets) == 0 {
		return text
	}

	sorted := make([]string, 0, len(secrets))
	pemTypes := map[string]struct{}{}
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		if pemType := aiPEMType(secret); pemType != "" {
			pemTypes[pemType] = struct{}{}
		}
		if isNonSensitiveScalar(secret) {
			continue
		}
		sorted = append(sorted, secret)
	}

	for pemType := range pemTypes {
		re := regexp.MustCompile(
			`(?s)-----BEGIN\s+` + regexp.QuoteMeta(pemType) + `\s*-----.*?-----END\s+` +
				regexp.QuoteMeta(pemType) + `\s*-----`,
		)
		text = re.ReplaceAllString(text, aiMaskedValue)
	}

	sort.Slice(sorted, func(i, j int) bool {
		return len(sorted[i]) > len(sorted[j])
	})

	for _, secret := range sorted {
		text = strings.ReplaceAll(text, secret, aiMaskedValue)
		if strings.Contains(secret, "\n") {
			escaped := strings.ReplaceAll(secret, "\n", `\n`)
			text = strings.ReplaceAll(text, escaped, aiMaskedValue)
		}
	}

	// yaml.v3 truncates long scalar values in unmarshal errors (e.g. `sk-supe...`).
	// Redact any backtick-quoted truncated prefix that matches a resolved secret.
	text = yamlTruncatedScalarPattern.ReplaceAllStringFunc(text, func(match string) string {
		sub := yamlTruncatedScalarPattern.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		prefix := sub[1]
		for _, secret := range sorted {
			if strings.HasPrefix(secret, prefix) {
				return "`" + aiMaskedValue + "`"
			}
		}
		return match
	})

	return text
}

// isNonSensitiveScalar avoids corrupting diagnostic prose (such as YAML line
// numbers like "line 10:" or boolean literals) when short numeric or boolean
// template values were resolved in the same file.
func isNonSensitiveScalar(v string) bool {
	if v == "true" || v == "false" {
		return true
	}
	if len(v) <= 3 {
		allDigits := true
		for i := range len(v) {
			if v[i] < '0' || v[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return true
		}
	}
	return false
}

func aiPEMType(v string) string {
	trimmed := strings.TrimSpace(v)
	trimmed = strings.ReplaceAll(trimmed, `\n`, "\n")
	lines := strings.Split(trimmed, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimLeft(line, " \t")
	}
	block, _ := pem.Decode([]byte(strings.Join(lines, "\n")))
	if block == nil {
		return ""
	}
	return block.Type
}

func maskAIError(err error, secrets []string) error {
	if err == nil || len(secrets) == 0 {
		return err
	}
	orig := err.Error()
	masked := maskAISecrets(orig, secrets)
	if masked == orig {
		return err
	}
	return errors.New(masked)
}

func maskAIWarnings(warnings []string, secrets []string) []string {
	if len(warnings) == 0 || len(secrets) == 0 {
		return warnings
	}
	masked := make([]string, len(warnings))
	for i, w := range warnings {
		masked[i] = maskAISecrets(w, secrets)
	}
	return masked
}
