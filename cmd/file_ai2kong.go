package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/kong/go-apiops/filebasics"
	"github.com/kong/go-database-reconciler/pkg/file"
	"github.com/spf13/cobra"
	"sigs.k8s.io/yaml"
)

var (
	convertSourceFile        string
	convertOutputFile        string
	convertOutputFormat      string
	ai2KongMinRuntimeVersion string
	ai2KongNoExpandEnvVars   bool
)

const managedByAIDeckTag = "managed_by:deck-ai"

func newAi2KongCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ai2kong",
		Short: "Generate Kong configuration from AI Gateway configuration",
		Long: `This command takes an AI Gateway 2.0 entity model and converts it to a standard decK state file.` +
			` It also adds the 'managed_by:deck-ai' tag which is used internally to all entities by default.` +
			"\n\nThe source file may be provided in either YAML or JSON; the format is auto-detected." +
			" The output format is controlled by the --format flag." +
			"\n\nEnvironment variable templates (${{ env \"DECK_...\" }}) are expanded before conversion" +
			" unless --no-expand-env-vars is set.",
		Args:    validateNoArgs,
		PreRunE: validateAi2KongFlags,
		RunE:    execute,
	}

	cmd.Flags().StringVarP(&convertSourceFile, "source", "s", "", "AI Gateway source file (required)")
	cmd.Flags().StringVarP(&convertOutputFile, "output-file", "o", "",
		"Output Kong decK file (optional, defaults to stdout)")
	cmd.Flags().StringVar(&convertOutputFormat, "format",
		string(filebasics.OutputFormatYaml), "output format: yaml or json")
	cmd.Flags().StringVar(&ai2KongMinRuntimeVersion, "min-runtime-version", "",
		"The AI Gateway version to convert the source for, in MAJOR.MINOR form (e.g. 2.2).\n"+
			"Conversion omits (and warns about) features newer than that version.\n"+
			"Defaults to the newest AI Gateway version this deck supports.")
	cmd.Flags().BoolVar(&ai2KongNoExpandEnvVars, "no-expand-env-vars",
		false, `do not expand ${{ env "DECK_VAR_NAME" }} placeholders in the output.`)

	return cmd
}

func validateAi2KongFlags(_ *cobra.Command, _ []string) error {
	if convertSourceFile == "" {
		return fmt.Errorf("--source/-s flag is required")
	}
	return nil
}

func execute(cmd *cobra.Command, _ []string) error {
	_ = sendAnalytics("file-ai2kong", "", modeAIGateway)

	format := strings.ToLower(getFormatFlagValue(cmd, convertOutputFormat))

	// Read source file (auto-detects YAML or JSON).
	sourceContent, err := filebasics.ReadFile(convertSourceFile)
	if err != nil {
		return fmt.Errorf("failed to read source file: %w", err)
	}

	minRuntimeVersion := aiGatewayMinRuntimeVersion
	if ai2KongMinRuntimeVersion != "" {
		minRuntimeVersion = ai2KongMinRuntimeVersion
	}

	envVarsMode := file.EnvVarsExpand
	if ai2KongNoExpandEnvVars {
		envVarsMode = file.EnvVarsSkip
	}

	converted, warnings, resolvedSecrets, err := convertAIGatewaySourceWithEnvVars(
		sourceContent, minRuntimeVersion, envVarsMode, true,
	)
	printAIWarnings(os.Stderr, warnings)
	if err != nil {
		return fmt.Errorf("conversion failed: %w", err)
	}

	// Add the default select_tags to the converted document's _info section
	doc, err := addDefaultSelectTags(converted)
	if err != nil {
		return maskAIError(err, resolvedSecrets)
	}

	// Write output in the requested format. An empty output file means stdout,
	// which filebasics represents as "-".
	outputFile := convertOutputFile
	if outputFile == "" {
		outputFile = "-"
	}
	if err := filebasics.WriteSerializedFile(outputFile, doc, filebasics.OutputFormat(format)); err != nil {
		return fmt.Errorf("failed to write output: %w", err)
	}

	return nil
}

// addDefaultSelectTags parses the converted YAML and ensures the _info section
// carries the default select_tags, creating _info if it is absent. It returns
// the mutated document as a map ready for serialization.
//
// Custom policies convert to a custom_plugins entity, which `gateway
// sync`/`gateway dump` (and `ai sync`/`ai dump`) only manage when explicitly
// asked via --include-plugin-definitions/--include-policy-definitions.
// This command does not set _info.include_plugin_definitions on the caller's behalf: doing so
// would silently pre-authorize that operation for whoever syncs
// the generated file, regardless of whether they hold the required role.
func addDefaultSelectTags(converted []byte) (map[string]interface{}, error) {
	var docMap map[string]interface{}
	if err := yaml.Unmarshal(converted, &docMap); err != nil {
		return nil, fmt.Errorf("failed to parse converted config: %w", err)
	}

	infoMap, ok := docMap["_info"].(map[string]interface{})
	if !ok {
		infoMap = map[string]interface{}{}
		docMap["_info"] = infoMap
	}
	infoMap["select_tags"] = []string{managedByAIDeckTag}

	return docMap, nil
}
