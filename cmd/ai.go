package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	ai2kong "github.com/Kong/ai-deck-converter/convert"
	"github.com/kong/go-database-reconciler/pkg/file"
	"github.com/spf13/cobra"
)

// aiGatewayDocsURL documents the supported way to manage AI Gateway
// configuration on Konnect.
const aiGatewayDocsURL = "https://developer.konghq.com/ai-gateway/kongctl"

// aiGatewayMinRuntimeVersion is the default conversion target of
// `file ai2kong` and `ai sync`: the newest AI Gateway release this deck
// supports. Both commands take --min-runtime-version to convert for an older
// release.
const aiGatewayMinRuntimeVersion = "2.4"

// flagIncludeCustomPolicyDefinitions is the `ai sync`/`ai dump` flag that opts
// in to managing/dumping the Kong plugin definition entity that AI Gateway
// custom_policies convert to (and revert from)
const flagIncludeCustomPolicyDefinitions = "include-policy-definitions"

// contentHasPluginDefinitions reports whether content declares a custom
// plugin definition, the Kong entity AI Gateway custom_policies convert to.
func contentHasPluginDefinitions(content *file.Content) bool {
	return content != nil && (len(content.CustomPluginDefinitions) != 0)
}

func newAiSubCmd() *cobra.Command {
	aiSubCmd := &cobra.Command{
		Use:   "ai [sub-command]...",
		Short: "Subcommand to host decK AI Gateway operations",
		Long:  `Subcommand to host decK AI Gateway operations.`,
	}

	return aiSubCmd
}

// convertAIGatewaySource converts an AI Gateway source to decK YAML, expanding
// DECK_ environment variable templates before conversion. All ERROR issues are
// returned as a single joined error, because the converter leaves the affected
// entities out of the output and syncing that would prune them. Warnings are
// returned even on error, as they often explain it.
//
// minRuntimeVersion is the MAJOR.MINOR AI Gateway release the converted
// configuration must run on; conversion omits (and warns about) features
// newer than it.
func convertAIGatewaySource(src []byte, minRuntimeVersion string) ([]byte, []string, error) {
	converted, warnings, _, err := convertAIGatewaySourceWithEnvVars(
		src, minRuntimeVersion, file.EnvVarsExpand, true,
	)
	return converted, warnings, err
}

// convertAIGatewaySourceWithEnvVars converts an AI Gateway source to decK YAML
// after rendering environment variable templates according to envVarsMode.
// When maskDiagnostics is true, resolved sensitive DECK_ environment variable
// values are redacted from returned errors and warnings.
func convertAIGatewaySourceWithEnvVars(
	src []byte,
	minRuntimeVersion string,
	envVarsMode file.RenderEnvVarsMode,
	maskDiagnostics bool,
) ([]byte, []string, []string, error) {
	rendered, resolvedSecrets, err := renderAITemplate(src, envVarsMode)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parsing template: %w", err)
	}

	result, err := ai2kong.Convert(rendered, ai2kong.Options{MinRuntimeVersion: minRuntimeVersion})
	if err != nil {
		if maskDiagnostics {
			err = maskAIError(err, resolvedSecrets)
		}
		return nil, nil, resolvedSecrets, err
	}

	var warnings []string
	var errs []error
	for _, issue := range result.Issues {
		if issue.Severity != ai2kong.Error {
			warnings = append(warnings, formatAIIssue(issue))
		} else {
			errs = append(errs, errors.New(formatAIIssue(issue)))
		}
	}
	if maskDiagnostics {
		warnings = maskAIWarnings(warnings, resolvedSecrets)
	}
	if len(errs) > 0 {
		joinedErr := errors.Join(errs...)
		if maskDiagnostics {
			joinedErr = maskAIError(joinedErr, resolvedSecrets)
		}
		return nil, warnings, resolvedSecrets, joinedErr
	}

	converted, err := result.Output.ToYAML()
	if err != nil {
		if maskDiagnostics {
			err = maskAIError(err, resolvedSecrets)
		}
		return nil, warnings, resolvedSecrets, err
	}
	return converted, warnings, resolvedSecrets, nil
}

// formatAIIssue renders an issue's reason prefixed with the entity it came from
// (e.g. `model "gpt-4o": ...`), as the reason alone does not say which entity
// is affected. The prefix is omitted for whichever of kind and name is empty.
func formatAIIssue(issue ai2kong.ConversionIssue) string {
	src := issue.Source
	switch {
	case src.Kind != "" && src.Name != "":
		return fmt.Sprintf("%s %q: %s", src.Kind, src.Name, issue.Reason)
	case src.Kind != "":
		return fmt.Sprintf("%s: %s", src.Kind, issue.Reason)
	case src.Name != "":
		return fmt.Sprintf("%q: %s", src.Name, issue.Reason)
	default:
		return issue.Reason
	}
}

// printAIWarnings writes conversion warnings, one per line, to w. When w is nil
// it defaults to os.Stderr. It is a no-op when there are no warnings.
func printAIWarnings(w io.Writer, warnings []string) {
	if len(warnings) == 0 {
		return
	}
	if w == nil {
		w = os.Stderr
	}
	for _, warning := range warnings {
		fmt.Fprintf(w, "Warning: %v\n", warning)
	}
}

// errAIManagedEntitiesOnKonnect is returned when a user attempts to sync/apply
// AI Gateway entities (tagged managed_by:deck-ai) to Konnect using decK. Those
// entities must be managed with kongctl instead.
func errAIManagedEntitiesOnKonnect() error {
	return fmt.Errorf(
		"AI Gateway entities (tagged %q) cannot be managed on Konnect using decK.\n"+
			"Use kongctl to manage AI Gateway configuration on Konnect instead: %s",
		managedByAIDeckTag, aiGatewayDocsURL)
}

// contentHasmanagedByAIDeckTag reports whether the configuration is marked as managed
// by the AI Gateway tooling, either via a select tag in _info or via the tags
// of any individual entity.
//
// AI Gateway configuration only ever contains services, routes, plugins,
// consumers, consumer groups, vaults and AI models (plus the plugins/routes
// nested under them), so those collections are checked explicitly instead of
// reflecting over the whole state file.
func contentHasmanagedByAIDeckTag(content *file.Content) bool {
	if content == nil {
		return false
	}
	if content.Info != nil && slices.Contains(content.Info.SelectorTags, managedByAIDeckTag) {
		return true
	}

	for i := range content.Services {
		s := &content.Services[i]
		if hasAIDeckTag(s.Tags) || fpluginsHaveTag(s.Plugins) {
			return true
		}
		for _, r := range s.Routes {
			if r != nil && (hasAIDeckTag(r.Tags) || fpluginsHaveTag(r.Plugins)) {
				return true
			}
		}
	}

	for i := range content.Routes {
		r := &content.Routes[i]
		if hasAIDeckTag(r.Tags) || fpluginsHaveTag(r.Plugins) {
			return true
		}
	}

	for i := range content.Plugins {
		if hasAIDeckTag(content.Plugins[i].Tags) {
			return true
		}
	}

	for i := range content.Consumers {
		c := &content.Consumers[i]
		if hasAIDeckTag(c.Tags) || fpluginsHaveTag(c.Plugins) {
			return true
		}
	}

	for i := range content.ConsumerGroups {
		cg := &content.ConsumerGroups[i]
		if hasAIDeckTag(cg.Tags) {
			return true
		}
		for _, c := range cg.Consumers {
			if c != nil && hasAIDeckTag(c.Tags) {
				return true
			}
		}
		for _, p := range cg.Plugins {
			if p != nil && hasAIDeckTag(p.Tags) {
				return true
			}
		}
	}

	for i := range content.Vaults {
		if hasAIDeckTag(content.Vaults[i].Tags) {
			return true
		}
	}

	for i := range content.AIModels {
		if hasAIDeckTag(content.AIModels[i].Tags) {
			return true
		}
	}

	return false
}

// fpluginsHaveTag reports whether any plugin in plugins carries managedByAIDeckTag.
func fpluginsHaveTag(plugins []*file.FPlugin) bool {
	for _, p := range plugins {
		if p != nil && hasAIDeckTag(p.Tags) {
			return true
		}
	}
	return false
}

// hasAIDeckTag reports whether a []*string Tags field contains managedByAIDeckTag.
func hasAIDeckTag(tags []*string) bool {
	for _, tag := range tags {
		if tag != nil && *tag == managedByAIDeckTag {
			return true
		}
	}
	return false
}
