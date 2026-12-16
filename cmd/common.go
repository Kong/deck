package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/blang/semver/v4"
	"github.com/fatih/color"
	"github.com/kong/deck/utils"
	"github.com/kong/go-database-reconciler/pkg/cprint"
	"github.com/kong/go-database-reconciler/pkg/diff"
	"github.com/kong/go-database-reconciler/pkg/dump"
	"github.com/kong/go-database-reconciler/pkg/file"
	"github.com/kong/go-database-reconciler/pkg/schema"
	"github.com/kong/go-database-reconciler/pkg/state"
	reconcilerUtils "github.com/kong/go-database-reconciler/pkg/utils"
	"github.com/kong/go-kong/kong"
	"github.com/spf13/cobra"
)

const exitCodeDiffDetection = 2

// getFormatFlagValue returns the effective format value for a command.
// CLI flag takes priority, then DECK_FORMAT env var, then the flag default.
func getFormatFlagValue(cmd *cobra.Command, flagValue string) string {
	if cmd.Flags().Changed("format") {
		return flagValue
	}
	if envVal := os.Getenv("DECK_FORMAT"); envVal != "" {
		return envVal
	}
	return flagValue
}

var (
	assumeYes        bool
	noMaskValues     bool
	syncCmdAssumeYes bool

	schemaRegistry *schema.Registry
)

type mode int

const (
	modeKonnect = iota
	modeKong
	modeKongEnterprise
	modeLocal
	modeAIGateway
)

const aiGatewayServer = "ai-gateway"

type ApplyType int

const (
	ApplyTypeFull ApplyType = iota
	ApplyTypePartial
)

const (
	KongRootPluginKey        = "plugins"
	KongRootAvailableKey     = "available_on_server"
	AIModelSelectorPluginKey = "ai-model-selector"
)

var jsonOutput diff.JSONOutputObject

func getMode(targetContent *file.Content) mode {
	if inKonnectMode(targetContent) {
		return modeKonnect
	} else if inAIGatewayMode(targetContent) {
		return modeAIGateway
	}
	return modeKong
}

func inAIGatewayMode(targetContent *file.Content) bool {
	if targetContent != nil && targetContent.Info != nil && targetContent.Info.SelectorTags != nil {
		for _, tag := range targetContent.Info.SelectorTags {
			if tag == managedByAIDeckTag {
				return true
			}
		}
	}

	return false
}

// workspaceExists checks if workspace exists in Kong or Konnect
func workspaceExists(ctx context.Context, config reconcilerUtils.KongClientConfig, workspaceName string,
	isKonnectMode bool,
) (bool, error) {
	rootConfig := config.ForWorkspace("")
	if workspaceName == "" {
		// default workspace always exists
		return true, nil
	}

	if rootConfig.SkipWorkspaceCrud {
		// if RBAC user, skip check
		return true, nil
	}

	if isKonnectMode {
		if workspaceName == "default" {
			// As commented on ticket(https://konghq.atlassian.net/browse/KOKO-3141) default workspace
			// should be treated as normal flow. Because there is always an implicit default workspace.
			return true, nil
		}
		konnectClient, err := GetKongClientForKonnectMode(ctx, &konnectConfig)
		if err != nil {
			return false, fmt.Errorf("creating Konnect client: %w", err)
		}
		konnectClient.SetKonnectFlag(true)
		exists, err := konnectClient.Workspaces.ExistsByName(ctx, &workspaceName)
		if err != nil {
			return false, fmt.Errorf("checking Konnect workspace exists: %w", err)
		}
		return exists, nil
	}
	// For Kong Gateway mode
	rootClient, err := reconcilerUtils.GetKongClient(rootConfig)
	if err != nil {
		return false, err
	}

	exists, err := rootClient.Workspaces.ExistsByName(ctx, &workspaceName)
	if err != nil {
		return false, fmt.Errorf("checking if workspace exists: %w", err)
	}
	return exists, nil
}

func getWorkspaceName(workspaceFlag string, targetContent *file.Content,
	enableJSONOutput bool,
) string {
	if workspaceFlag != targetContent.Workspace && workspaceFlag != "" {
		warning := fmt.Sprintf("Workspace '%v' specified via --workspace flag is "+
			"different from workspace '%v' found in state file(s).", workspaceFlag, targetContent.Workspace)
		if enableJSONOutput {
			jsonOutput.Warnings = append(jsonOutput.Warnings, warning)
		} else {
			cprint.DeletePrintf("Warning: " + warning + "\n")
		}
		return workspaceFlag
	}
	return targetContent.Workspace
}

func evaluateTargetRuntimeGroupOrControlPlaneName(targetContent *file.Content) error {
	targetControlPlane := targetContent.Konnect.ControlPlaneName
	targetRuntimeGroup := targetContent.Konnect.RuntimeGroupName
	if targetControlPlane != "" && targetRuntimeGroup != "" {
		return errors.New(`cannot set both runtime_group_name and control_plane_name. ` +
			`Please use only control_plane_name`)
	}
	targetFromFile := targetControlPlane
	if targetFromFile == "" {
		targetFromFile = targetRuntimeGroup
	}
	targetFromCLI := konnectControlPlane
	if targetFromCLI == "" {
		targetFromCLI = konnectRuntimeGroup
	}
	if targetFromCLI != "" && targetFromFile != targetFromCLI {
		return fmt.Errorf("warning: control plane '%v' specified via "+
			"--konnect-[control-plane|runtime-group]-name flag is "+
			"different from '%v' found in state file(s)",
			targetFromCLI, targetFromFile)
	}
	if targetControlPlane != "" {
		konnectControlPlane = targetControlPlane
	}
	if targetRuntimeGroup != "" {
		konnectControlPlane = targetRuntimeGroup
	}
	return nil
}

func RemoveConsumerPlugins(targetContentPlugins []file.FPlugin) []file.FPlugin {
	filteredPlugins := []file.FPlugin{}

	for _, plugin := range targetContentPlugins {
		if plugin.Consumer == nil && plugin.ConsumerGroup == nil {
			filteredPlugins = append(filteredPlugins, plugin)
		}
	}
	return filteredPlugins
}

func syncMain(ctx context.Context, filenames []string, dry bool, parallelism,
	delay int, workspace string, enableJSONOutput bool, applyType ApplyType,
) error {
	// read target file
	if enableJSONOutput {
		initJSONOutput()
	}
	targetContent, err := file.GetContentFromFiles(filenames, false)
	if err != nil {
		return err
	}
	return syncContent(ctx, targetContent, dry, parallelism, delay, workspace, enableJSONOutput, applyType, "")
}

// initJSONOutput resets the shared JSON output report at the start of a command.
// It is called by the command entrypoints (rather than syncContent) so that
// warnings a command emits before diffing — e.g. AI Gateway conversion
// warnings — are not clobbered.
func initJSONOutput() {
	jsonOutput.Errors = []string{}
	jsonOutput.Warnings = []string{}
	jsonOutput.Changes = diff.EntityChanges{
		Creating:         []diff.EntityState{},
		Updating:         []diff.EntityState{},
		Deleting:         []diff.EntityState{},
		DroppedCreations: []diff.EntityState{},
		DroppedUpdates:   []diff.EntityState{},
		DroppedDeletions: []diff.EntityState{},
	}
}

// syncContent performs the sync/diff/apply operation against Kong for an
// already-loaded target configuration. It is the shared back half of syncMain,
// reused by commands (such as `ai sync`) that build their target content
// in-memory rather than reading it from files. Callers are responsible for
// calling initJSONOutput when JSON output is enabled.
//
// minRuntimeVersion is the AI Gateway version the target content was converted
// for, or "" when it was not converted (gateway sync/apply/diff paths). It is
// only used for the older-target advisory below.
func syncContent(ctx context.Context, targetContent *file.Content, dry bool, parallelism,
	delay int, workspace string, enableJSONOutput bool, applyType ApplyType,
	minRuntimeVersion string,
) error {
	err := validateSkipConsumersWithLookupTags(targetContent)
	if err != nil {
		return err
	}

	if dumpConfig.SkipConsumers {
		targetContent.Consumers = []file.FConsumer{}
		targetContent.ConsumerGroups = []file.FConsumerGroupObject{}
		targetContent.Plugins = RemoveConsumerPlugins(targetContent.Plugins)
	}
	if dumpConfig.SkipCACerts {
		targetContent.CACertificates = []file.FCACertificate{}
	}

	cmd := "sync"
	if applyType == ApplyTypePartial {
		cmd = "apply"
		dumpConfig.IsPartialApply = true
	} else {
		// Explicitly set this here as dumpConfig is a global var
		dumpConfig.IsPartialApply = false
	}

	if dry {
		cmd = "diff"
	}

	dumpConfig.SkipHashForBasicAuth = determineSkipHashForBasicAuth(*targetContent, dumpConfig)
	dumpConfig.DiagnosticPolicy = diagnosticPolicy

	var kongClient *kong.Client
	mode := getMode(targetContent)
	isKonnect := false
	workspaceName := getWorkspaceName(workspace, targetContent, enableJSONOutput)

	if mode == modeKonnect {
		// AI Gateway entities (tagged managed_by:deck-ai) must be managed with
		// kongctl on Konnect, not decK. Fail fast before any Konnect calls.
		if contentHasmanagedByAIDeckTag(targetContent) {
			return errAIManagedEntitiesOnKonnect()
		}

		isKonnect = true

		if skipDefaultsFill {
			dumpConfig.SkipDefaults = true
		}
		if targetContent.Konnect != nil {
			if err := evaluateTargetRuntimeGroupOrControlPlaneName(targetContent); err != nil {
				return err
			}
		}
		if konnectRuntimeGroup != "" {
			konnectControlPlane = konnectRuntimeGroup
		}
		konnectConfig.TLSConfig = rootConfig.TLSConfig
		konnectConfig.WorkspaceName = ""
		if workspaceName != "" && workspaceName != "default" {
			konnectConfig.WorkspaceName = workspaceName
		}
		kongClient, err = GetKongClientForKonnectMode(ctx, &konnectConfig)
		if err != nil {
			return err
		}
		kongClient.SetKonnectFlag(true)
		dumpConfig.KonnectControlPlane = konnectControlPlane
	}

	if dumpConfig.SkipHashForBasicAuth && mode != modeKonnect {
		return errors.New("skip-hash-for-basic-auth functionality can be used with Konnect only")
	}

	if dumpConfig.SkipReferenceValidation && mode != modeKonnect {
		return errors.New("skip-plugin-reference-validation functionality can be used with Konnect only")
	}

	rootClient, err := reconcilerUtils.GetKongClient(rootConfig)
	if err != nil {
		return err
	}

	// prepare to read the current state from Kong
	var wsConfig reconcilerUtils.KongClientConfig

	// load Kong version after workspace
	var kongVersion string
	var parsedKongVersion semver.Version
	if mode == modeKonnect {
		kongVersion = fetchKonnectKongVersion()
	} else {
		wsConfig = rootConfig.ForWorkspace(workspaceName)
		kongVersion, err = fetchKongVersion(ctx, wsConfig)
		if err != nil {
			return fmt.Errorf("reading Kong version: %w", err)
		}
	}
	parsedKongVersion, err = reconcilerUtils.ParseKongVersion(kongVersion)
	if err != nil {
		return fmt.Errorf("parsing Kong version: %w", err)
	}

	// Warn if trying to sync to an older version of AI Gateway runtime
	if minRuntimeVersion != "" {
		warnConversionTargetNewerThanGateway(parsedKongVersion, minRuntimeVersion, enableJSONOutput)
	}

	if parsedKongVersion.GTE(reconcilerUtils.Kong300Version) &&
		targetContent.FormatVersion != utils.FormatVersion30 {
		formatVersion := targetContent.FormatVersion
		if formatVersion == "" {
			formatVersion = utils.DefaultFormatVersion
		}
		return fmt.Errorf(
			"cannot apply '%s' config format version to Kong version 3.0 or above.\n"+
				reconcilerUtils.UpgradeMessage, formatVersion)
	}

	// TODO: instead of guessing the cobra command here, move the sendAnalytics
	// call to the RunE function. That is not trivial because it requires the
	// workspace name and kong client to be present on that level.
	_ = sendAnalytics(cmd, kongVersion, mode)

	workspaceExists, err := workspaceExists(ctx, rootConfig, workspaceName, isKonnect)
	if err != nil {
		return err
	}

	if kongClient == nil {
		kongClient, err = reconcilerUtils.GetKongClient(wsConfig)
		if err != nil {
			return err
		}
	}

	schemaRegistry = schema.NewRegistry(kongClient, mode == modeKonnect)
	dumpConfig.SchemaRegistry = schemaRegistry

	dumpConfig.IsConsumerGroupPolicyOverrideSet = determinePolicyOverride(*targetContent, dumpConfig)
	dumpConfig.IncludePluginDefinitions = determineIncludePluginDefinitions(*targetContent, dumpConfig)

	dumpConfig.SelectorTags, err = determineSelectorTag(*targetContent, dumpConfig)
	if err != nil {
		return err
	}

	dumpConfig.LookUpSelectorTagsConsumers, err = determineLookUpSelectorTagsConsumers(*targetContent)
	if err != nil {
		return fmt.Errorf("error determining lookup selector tags for consumers: %w", err)
	}

	if dumpConfig.LookUpSelectorTagsConsumers != nil {
		consumersGlobal, err := dump.GetAllConsumers(ctx, kongClient, dumpConfig.LookUpSelectorTagsConsumers)
		if err != nil {
			return fmt.Errorf("error retrieving global consumers via lookup selector tags: %w", err)
		}
		for _, c := range consumersGlobal {
			targetContent.Consumers = append(targetContent.Consumers, file.FConsumer{Consumer: *c})
		}
	}

	if dumpConfig.SkipConsumersWithConsumerGroups {
		ok, err := validateSkipConsumersWithConsumerGroups(*targetContent, dumpConfig)
		if err != nil || !ok {
			return err
		}
	}

	dumpConfig.LookUpSelectorTagsConsumerGroups, err = determineLookUpSelectorTagsConsumerGroups(*targetContent)
	if err != nil {
		return fmt.Errorf("error determining lookup selector tags for consumer groups: %w", err)
	}

	if dumpConfig.LookUpSelectorTagsConsumerGroups != nil {
		consumerGroupsGlobal, err := dump.GetAllConsumerGroups(ctx, kongClient, dumpConfig.LookUpSelectorTagsConsumerGroups,
			dump.DefaultLookupTag)
		if err != nil {
			return fmt.Errorf("error retrieving global consumer groups via lookup selector tags: %w", err)
		}
		consumersExistInTargetContent := len(targetContent.Consumers) > 0
		for _, c := range consumerGroupsGlobal {
			cgo := file.FConsumerGroupObject{
				ConsumerGroup: *c.ConsumerGroup,
			}
			if len(c.Consumers) > 0 {
				addUniqueConsumersInTargetContent(targetContent, c.Consumers, &cgo, consumersExistInTargetContent)
			}
			targetContent.ConsumerGroups = append(targetContent.ConsumerGroups, cgo)
		}
	}

	dumpConfig.LookUpSelectorTagsRoutes, err = determineLookUpSelectorTagsRoutes(*targetContent)
	if err != nil {
		return fmt.Errorf("error determining lookup selector tags for routes: %w", err)
	}

	if dumpConfig.LookUpSelectorTagsRoutes != nil {
		routesGlobal, err := dump.GetAllRoutes(ctx, kongClient, dumpConfig.LookUpSelectorTagsRoutes)
		if err != nil {
			return fmt.Errorf("error retrieving global routes via lookup selector tags: %w", err)
		}
		for _, r := range routesGlobal {
			targetContent.Routes = append(targetContent.Routes, file.FRoute{Route: *r})
		}
	}

	dumpConfig.LookUpSelectorTagsServices, err = determineLookUpSelectorTagsServices(*targetContent)
	if err != nil {
		return fmt.Errorf("error determining lookup selector tags for services: %w", err)
	}

	if dumpConfig.LookUpSelectorTagsServices != nil {
		servicesGlobal, err := dump.GetAllServices(ctx, kongClient, dumpConfig.LookUpSelectorTagsServices)
		if err != nil {
			return fmt.Errorf("error retrieving global services via lookup selector tags: %w", err)
		}
		for _, r := range servicesGlobal {
			targetContent.Services = append(targetContent.Services, file.FService{Service: *r})
		}
	}

	dumpConfig.LookUpSelectorTagsPartials, err = determineLookUpSelectorTagsPartials(*targetContent)
	if err != nil {
		return fmt.Errorf("error determining lookup selector tags for partials: %w", err)
	}

	if dumpConfig.LookUpSelectorTagsPartials != nil {
		partialsGlobal, err := dump.GetAllPartials(ctx, kongClient, dumpConfig.LookUpSelectorTagsPartials)
		if err != nil {
			return fmt.Errorf("error retrieving global partials via lookup selector tags: %w", err)
		}
		for _, p := range partialsGlobal {
			targetContent.Partials = append(targetContent.Partials, file.FPartial{Partial: *p})
		}
	}

	if reconcilerUtils.Kong340Version.LTE(parsedKongVersion) {
		dumpConfig.IsConsumerGroupScopedPluginSupported = true
	}

	// read the current state
	var currentState *state.KongState
	if workspaceExists {
		currentState, err = fetchCurrentState(ctx, kongClient, dumpConfig)
		if err != nil {
			return err
		}
	} else {
		// inject empty state
		currentState, err = state.NewKongState()
		if err != nil {
			return err
		}

		if enableJSONOutput {
			workspace := diff.EntityState{
				Name: wsConfig.Workspace,
				Kind: "workspace",
			}
			jsonOutput.Changes.Creating = append(jsonOutput.Changes.Creating, workspace)
		} else {
			cprint.CreatePrintln("Creating workspace", wsConfig.Workspace)
		}
		if !dry {
			if mode == modeKonnect {
				_, err = kongClient.Workspaces.Create(ctx, &kong.Workspace{Name: &konnectConfig.WorkspaceName})
			} else {
				_, err = rootClient.Workspaces.Create(ctx, &kong.Workspace{Name: &wsConfig.Workspace})
			}
			if err != nil {
				return err
			}
		}
	}
	// read the target state
	rawState, err := file.Get(ctx, targetContent, file.RenderConfig{
		CurrentState:     currentState,
		KongVersion:      parsedKongVersion,
		DiagnosticPolicy: diagnosticPolicy,
	}, dumpConfig, kongClient)
	if err != nil {
		return err
	}
	if err := checkForRBACResources(*rawState, dumpConfig.RBACResourcesOnly); err != nil {
		return err
	}
	if err := checkForPluginDefinitions(*rawState, dumpConfig.IncludePluginDefinitions); err != nil {
		return err
	}
	targetState, err := state.Get(rawState)
	if err != nil {
		return err
	}

	totalOps, err := performDiff(
		ctx, currentState, targetState, dry, parallelism, delay, kongClient, mode == modeKonnect,
		enableJSONOutput, applyType,
	)
	if err != nil {
		if enableJSONOutput {
			var errs reconcilerUtils.ErrArray
			if errors.As(err, &errs) {
				jsonOutput.Errors = append(jsonOutput.Errors, errs.ErrorList()...)
			} else {
				jsonOutput.Errors = append(jsonOutput.Errors, err.Error())
			}
		} else {
			return err
		}
	}
	if diffCmdNonZeroExitCode && totalOps > 0 {
		os.Exit(exitCodeDiffDetection)
	}
	if enableJSONOutput {
		jsonOutputBytes, jsonErr := json.MarshalIndent(jsonOutput, "", "\t")
		if jsonErr != nil {
			return err
		}
		jsonOutputString := string(jsonOutputBytes)
		if !noMaskValues {
			jsonOutputString = diff.MaskEnvVarValue(jsonOutputString)
		}

		cprint.BluePrintLn(jsonOutputString + "\n")
	}
	return nil
}

func validateSkipConsumersWithLookupTags(targetContent *file.Content) error {
	if dumpConfig.SkipConsumers && targetContent.Info != nil && targetContent.Info.LookUpSelectorTags != nil &&
		(targetContent.Info.LookUpSelectorTags.Consumers != nil ||
			targetContent.Info.LookUpSelectorTags.ConsumerGroups != nil) {
		return errors.New("cannot use --skip-consumers with default lookup tags for consumers or consumer groups")
	}
	return nil
}

func addUniqueConsumersInTargetContent(targetContent *file.Content, consumers []*kong.Consumer,
	consumerGroupObject *file.FConsumerGroupObject,
	consumersExistInTargetContent bool,
) {
	containsConsumerInTargetContent := func(consumer *kong.Consumer) (bool, int) {
		for i, c := range targetContent.Consumers {
			if c.ID != nil && consumer.ID != nil && *c.ID == *consumer.ID {
				return true, i
			} else if c.Username != nil && consumer.Username != nil && *c.Username == *consumer.Username {
				return true, i
			} else if c.CustomID != nil && consumer.CustomID != nil && *c.CustomID == *consumer.CustomID {
				return true, i
			}
		}
		return false, -1
	}

	consumerGroup := &consumerGroupObject.ConsumerGroup

	for _, consumer := range consumers {
		found, index := containsConsumerInTargetContent(consumer)
		if !found {
			targetContent.Consumers = append(targetContent.Consumers, file.FConsumer{
				Consumer: *consumer,
				Groups: []*kong.ConsumerGroup{
					consumerGroup,
				},
			})
			consumerGroupObject.Consumers = append(consumerGroupObject.Consumers, consumer)
		} else {
			groups := targetContent.Consumers[index].Groups

			if !consumersExistInTargetContent {
				groups = append(groups, consumerGroup)
				targetContent.Consumers[index].Groups = groups
				consumerGroupObject.Consumers = append(consumerGroupObject.Consumers, consumer)

				continue
			}

			groupExists := false
			for _, g := range groups {
				if g.ID != nil && consumerGroup.ID != nil && *g.ID == *consumerGroup.ID {
					groupExists = true
					break
				} else if g.Name != nil && consumerGroup.Name != nil && *g.Name == *consumerGroup.Name {
					groupExists = true
					break
				}
			}
			if groupExists {
				consumerGroupObject.Consumers = append(consumerGroupObject.Consumers, consumer)
			}
		}
	}
}

func validateSkipConsumersWithConsumerGroups(targetContent file.Content, config dump.Config) (bool, error) {
	if len(targetContent.Consumers) > 0 {
		for _, consumer := range targetContent.Consumers {
			if consumer.Groups != nil {
				return false, fmt.Errorf("can not use --skip-consumers-with-consumer-groups while adding consumers.groups")
			}
		}
	}

	if len(config.SelectorTags) == 0 {
		printFn := color.New(color.FgYellow, color.Bold).PrintfFunc()
		printFn("--skip-consumers-with-consumer-groups flag is added, but no select tags are specified.\n" +
			"This can lead to unintended changes.\n\n")

		if !syncCmdAssumeYes {
			ok, err := reconcilerUtils.Confirm("> Do you wish to continue? ")
			if err != nil {
				return false, err
			}
			if !ok {
				return false, nil
			}
		}
	}

	return true, nil
}

func determinePolicyOverride(targetContent file.Content, config dump.Config) bool {
	if config.IsConsumerGroupPolicyOverrideSet {
		return true
	}

	if targetContent.Info != nil && targetContent.Info.ConsumerGroupPolicyOverrides {
		return targetContent.Info.ConsumerGroupPolicyOverrides
	}

	return false
}

func determineSkipHashForBasicAuth(targetContent file.Content, config dump.Config) bool {
	if config.SkipHashForBasicAuth {
		return true
	}

	if targetContent.Info != nil && targetContent.Info.SkipHashForBasicAuth {
		return targetContent.Info.SkipHashForBasicAuth
	}

	return false
}

func determineLookUpSelectorTagsConsumerGroups(targetContent file.Content) ([]string, error) {
	if targetContent.Info != nil &&
		targetContent.Info.LookUpSelectorTags != nil &&
		targetContent.Info.LookUpSelectorTags.ConsumerGroups != nil {
		if len(targetContent.Info.LookUpSelectorTags.ConsumerGroups) == 0 {
			return nil, fmt.Errorf("global consumer groups specified but no global tags")
		}
		reconcilerUtils.RemoveDuplicates(&targetContent.Info.LookUpSelectorTags.ConsumerGroups)
		sort.Strings(targetContent.Info.LookUpSelectorTags.ConsumerGroups)
		return targetContent.Info.LookUpSelectorTags.ConsumerGroups, nil

	}
	return nil, nil
}

func determineLookUpSelectorTagsConsumers(targetContent file.Content) ([]string, error) {
	if targetContent.Info != nil &&
		targetContent.Info.LookUpSelectorTags != nil &&
		targetContent.Info.LookUpSelectorTags.Consumers != nil {
		if len(targetContent.Info.LookUpSelectorTags.Consumers) == 0 {
			return nil, fmt.Errorf("global consumers specified but no global tags")
		}
		reconcilerUtils.RemoveDuplicates(&targetContent.Info.LookUpSelectorTags.Consumers)
		sort.Strings(targetContent.Info.LookUpSelectorTags.Consumers)
		return targetContent.Info.LookUpSelectorTags.Consumers, nil

	}
	return nil, nil
}

func determineLookUpSelectorTagsRoutes(targetContent file.Content) ([]string, error) {
	if targetContent.Info != nil &&
		targetContent.Info.LookUpSelectorTags != nil &&
		targetContent.Info.LookUpSelectorTags.Routes != nil {
		if len(targetContent.Info.LookUpSelectorTags.Routes) == 0 {
			return nil, fmt.Errorf("global routes specified but no global tags")
		}
		reconcilerUtils.RemoveDuplicates(&targetContent.Info.LookUpSelectorTags.Routes)
		sort.Strings(targetContent.Info.LookUpSelectorTags.Routes)
		return targetContent.Info.LookUpSelectorTags.Routes, nil

	}
	return nil, nil
}

func determineLookUpSelectorTagsServices(targetContent file.Content) ([]string, error) {
	if targetContent.Info != nil &&
		targetContent.Info.LookUpSelectorTags != nil &&
		targetContent.Info.LookUpSelectorTags.Services != nil {
		if len(targetContent.Info.LookUpSelectorTags.Services) == 0 {
			return nil, fmt.Errorf("global services specified but no global tags")
		}
		reconcilerUtils.RemoveDuplicates(&targetContent.Info.LookUpSelectorTags.Services)
		sort.Strings(targetContent.Info.LookUpSelectorTags.Services)
		return targetContent.Info.LookUpSelectorTags.Services, nil

	}
	return nil, nil
}

func determineLookUpSelectorTagsPartials(targetContent file.Content) ([]string, error) {
	if targetContent.Info != nil &&
		targetContent.Info.LookUpSelectorTags != nil &&
		targetContent.Info.LookUpSelectorTags.Partials != nil {
		if len(targetContent.Info.LookUpSelectorTags.Partials) == 0 {
			return nil, fmt.Errorf("global partials specified but no global tags")
		}
		reconcilerUtils.RemoveDuplicates(&targetContent.Info.LookUpSelectorTags.Partials)
		sort.Strings(targetContent.Info.LookUpSelectorTags.Partials)
		return targetContent.Info.LookUpSelectorTags.Partials, nil

	}
	return nil, nil
}

func determineSelectorTag(targetContent file.Content, config dump.Config) ([]string, error) {
	if targetContent.Info != nil {
		if len(targetContent.Info.SelectorTags) > 0 {
			reconcilerUtils.RemoveDuplicates(&targetContent.Info.SelectorTags)
			if len(config.SelectorTags) > 0 {
				sort.Strings(config.SelectorTags)
				sort.Strings(targetContent.Info.SelectorTags)
				if !reflect.DeepEqual(config.SelectorTags, targetContent.Info.SelectorTags) {
					return nil, fmt.Errorf(`tags specified in the state file (%v) and via --select-tags flag (%v) are different.
					decK expects tags to be specified in either via flag or via state file.
					In case both are specified, they must match`, targetContent.Info.SelectorTags, config.SelectorTags)
				}
				// Both present and equal, return whichever
				return targetContent.Info.SelectorTags, nil
			}
			// Only targetContent.Info.SelectorTags present
			return targetContent.Info.SelectorTags, nil
		}
	}
	// Either targetContent.Info or targetContent.Info.SelectorTags is empty, return config tags
	return config.SelectorTags, nil
}

func fetchCurrentState(ctx context.Context, client *kong.Client, dumpConfig dump.Config) (*state.KongState, error) {
	rawState, err := dump.Get(ctx, client, dumpConfig)
	if err != nil {
		return nil, err
	}

	currentState, err := state.Get(rawState)
	if err != nil {
		return nil, err
	}
	return currentState, nil
}

// ServerGetter is an interface for getting the server information from Kong.
type ServerGetter interface {
	Server(context.Context) (string, error)
}

// This function uses client.Server to check for the Server header in the response.
// If the server header contains "ai-gateway", it returns true.
// If client.Server fails, it falls back to checking if "ai-model-selector" plugin exists in kongRoot.
// For it to be considered an AI Gateway, the major Kong version must be 2.
// Note that this takes client as input, and does not use the default client.
// Therefore, the client configuration including headers, non-default addresses are respected.
func isAIGatewayInstance(ctx context.Context, client ServerGetter, kongRoot map[string]interface{}) bool {
	server, err := client.Server(ctx)
	if err == nil && strings.Contains(server, aiGatewayServer) {
		return true
	}

	// Check Kong version - must be major version 2 for AI Gateway
	version, ok := kongRoot["version"].(string)
	if !ok {
		return false
	}
	parsedVersion, _ := reconcilerUtils.ParseKongVersion(version)
	if parsedVersion.Major != 2 {
		return false
	}

	// Fallback: check if ai-model-selector plugin exists in kongRoot
	plugins, ok := kongRoot[KongRootPluginKey].(map[string]interface{})
	if !ok {
		return false
	}

	available, ok := plugins[KongRootAvailableKey].(map[string]interface{})
	if !ok {
		return false
	}

	_, hasAIModelSelector := available[AIModelSelectorPluginKey]
	return hasAIModelSelector
}

func performDiff(ctx context.Context, currentState, targetState *state.KongState,
	dry bool, parallelism int, delay int, client *kong.Client, isKonnect bool,
	enableJSONOutput bool, applyType ApplyType,
) (int, error) {
	shouldSkipDeletes := applyType == ApplyTypePartial

	s, err := diff.NewSyncer(diff.SyncerOpts{
		CurrentState:       currentState,
		TargetState:        targetState,
		KongClient:         client,
		StageDelaySec:      delay,
		NoMaskValues:       noMaskValues,
		IsKonnect:          isKonnect,
		NoDeletes:          shouldSkipDeletes,
		SkipSchemaDefaults: isKonnect && skipDefaultsFill,
		SchemaRegistry:     schemaRegistry,
	})
	if err != nil {
		return 0, err
	}

	stats, errs, changes := s.Solve(ctx, parallelism, dry, enableJSONOutput)
	totalOps := stats.CreateOps.Count() + stats.UpdateOps.Count() + stats.DeleteOps.Count()
	// print stats before error to report completed operations
	if !enableJSONOutput {
		printStats(stats)
	} else {
		jsonOutput.Changes = diff.EntityChanges{
			Creating:         append(jsonOutput.Changes.Creating, changes.Creating...),
			Updating:         append(jsonOutput.Changes.Updating, changes.Updating...),
			Deleting:         append(jsonOutput.Changes.Deleting, changes.Deleting...),
			DroppedCreations: append(jsonOutput.Changes.DroppedCreations, changes.DroppedCreations...),
			DroppedUpdates:   append(jsonOutput.Changes.DroppedUpdates, changes.DroppedUpdates...),
			DroppedDeletions: append(jsonOutput.Changes.DroppedDeletions, changes.DroppedDeletions...),
		}
		jsonOutput.Summary = diff.Summary{
			Creating: stats.CreateOps.Count(),
			Updating: stats.UpdateOps.Count(),
			Deleting: stats.DeleteOps.Count(),
			Total:    totalOps,
		}
	}
	if errs != nil {
		return int(totalOps), reconcilerUtils.ErrArray{Errors: errs}
	}

	return int(totalOps), nil
}

// validateAddress ensures that addr is a well-formed http/https URL
func validateAddress(addr string) error {
	u, err := url.ParseRequestURI(addr)
	if err != nil {
		return fmt.Errorf("invalid Kong address %q: %w", addr, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("invalid scheme %q in Kong address: must be http or https", u.Scheme)
	}
	return nil
}

func fetchKongRootAndVersion(
	ctx context.Context,
	config reconcilerUtils.KongClientConfig,
) (map[string]interface{}, string, error) {
	var version string

	workspace := config.Workspace

	// remove workspace to be able to call top-level / endpoint
	config.Workspace = ""
	client, err := reconcilerUtils.GetKongClient(config)
	if err != nil {
		return nil, "", err
	}
	root, err := client.Root(ctx)
	if err != nil {
		if workspace == "" {
			return nil, "", err
		}

		cleanAddr := reconcilerUtils.CleanAddress(config.Address)

		// Validate address scheme before constructing the fallback URL.
		if err := validateAddress(cleanAddr); err != nil {
			return nil, "", err
		}

		// validWorkspaceName matches only safe workspace name characters, preventing path traversal.
		// Accepted characters: alphanumerics and '.', '-', '_', '~'.
		validWorkspaceName := regexp.MustCompile(`^[a-zA-Z0-9._\-~]+$`)
		// Validate workspace name to prevent path traversal.
		if !validWorkspaceName.MatchString(workspace) {
			return nil, "",
				fmt.Errorf("invalid workspace name %q: only alphanumerics or '.', '-', '_', and '~' are accepted", workspace)
		}

		// try with workspace path
		target, err := url.JoinPath(cleanAddr, workspace, "kong")
		if err != nil {
			return nil, "", err
		}
		req, err := http.NewRequest("GET", target, nil)
		if err != nil {
			return nil, "", err
		}
		var resp map[string]interface{}
		_, err = client.Do(ctx, req, &resp)
		if err != nil {
			return nil, "", err
		}
		version = resp["version"].(string)
		return resp, version, nil
	}
	version = root["version"].(string)
	return root, version, nil
}

func fetchKongVersion(ctx context.Context, config reconcilerUtils.KongClientConfig) (string, error) {
	_, version, err := fetchKongRootAndVersion(ctx, config)
	return version, err
}

// warnConversionTargetNewerThanGateway warns when an AI Gateway conversion
// target (syncContent's minRuntimeVersion) postdates the AI gateway being
// synced to.
func warnConversionTargetNewerThanGateway(gateway semver.Version, minRuntimeVersion string, jsonOutputEnabled bool) {
	target, err := semver.ParseTolerant(minRuntimeVersion)
	if err != nil {
		return
	}

	if gateway.LT(target) {
		warning := fmt.Sprintf(
			"converting AI Gateway sources for %s, but the target Kong gateway is %s. "+
				"Entities newer than the gateway will fail to sync. "+
				"Use --min-runtime-version %d.%d to convert for the target gateway instead.",
			minRuntimeVersion, gateway, gateway.Major, gateway.Minor)
		if jsonOutputEnabled {
			jsonOutput.Warnings = append(jsonOutput.Warnings, warning)
		} else {
			cprint.UpdatePrintf("Warning: %s\n", warning)
		}
	}
}

func validateNoArgs(_ *cobra.Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("positional arguments are not valid for this command, " +
			"please use flags instead")
	}
	return nil
}

func checkForRBACResources(content reconcilerUtils.KongRawState,
	rbacResourcesOnly bool,
) error {
	proxyConfig := containsProxyConfiguration(content)
	rbacConfig := containsRBACConfiguration(content)
	if proxyConfig && rbacConfig {
		common := "At a time, state file(s) must entirely consist of either proxy " +
			"configuration or RBAC configuration."
		if rbacResourcesOnly {
			return fmt.Errorf("when --rbac-resources-only is used, state file(s) "+
				"cannot contain any resources other than RBAC resources. %s", common)
		}
		return fmt.Errorf("state file(s) contains RBAC resources. "+
			"Please use --rbac-resources-only flag to manage these resources. %s", common)
	}
	return nil
}

func containsProxyConfiguration(content reconcilerUtils.KongRawState) bool {
	return len(content.Services) != 0 ||
		len(content.Routes) != 0 ||
		len(content.Plugins) != 0 ||
		len(content.FilterChains) != 0 ||
		len(content.Upstreams) != 0 ||
		len(content.Certificates) != 0 ||
		len(content.CACertificates) != 0 ||
		len(content.Consumers) != 0
}

func containsRBACConfiguration(content reconcilerUtils.KongRawState) bool {
	return len(content.RBACRoles) != 0
}

func determineIncludePluginDefinitions(targetContent file.Content, config dump.Config) bool {
	if config.IncludePluginDefinitions {
		return true
	}

	if targetContent.Info != nil && targetContent.Info.IncludePluginDefinitions {
		return targetContent.Info.IncludePluginDefinitions
	}

	return false
}

func checkForPluginDefinitions(content reconcilerUtils.KongRawState, includePluginDefinitions bool) error {
	if containsPluginDefinitions(content) && !includePluginDefinitions {
		return fmt.Errorf("state file(s) contains plugin definitions. " +
			"Please use --include-plugin-definitions flag to manage these resources")
	}
	return nil
}

func containsPluginDefinitions(content reconcilerUtils.KongRawState) bool {
	return len(content.ClonedPluginDefinitions) != 0 || len(content.CustomPluginDefinitions) != 0
}

func sendAnalytics(cmd, kongVersion string, mode mode) error {
	if disableAnalytics {
		return nil
	}
	var modeStr string
	switch mode {
	case modeKong:
		modeStr = "kong"
	case modeKonnect:
		modeStr = "konnect"
	case modeKongEnterprise:
		modeStr = "enterprise"
	case modeLocal:
		modeStr = "local"
	case modeAIGateway:
		modeStr = "ai-gateway"
	}
	return reconcilerUtils.SendAnalytics(cmd, VERSION, kongVersion, modeStr)
}

func inKonnectMode(targetContent *file.Content) bool {
	if targetContent != nil && targetContent.Konnect != nil {
		return true
	} else if rootConfig.Address != defaultKongURL {
		return false
	} else if konnectConfig.Token != "" {
		return true
	} else if konnectConnectionDesired {
		return true
	}
	return false
}
