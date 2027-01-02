package kong2tf

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type importConfig struct {
	controlPlaneID *string
	importValues   map[string]*string
	provider       Provider
}

func terraformResourceType(provider Provider, entityType string) string {
	if provider == ProviderKongGateway {
		return "kong-gateway_" + strings.TrimPrefix(entityType, "gateway_")
	}
	return "konnect_" + entityType
}

func providerForImport(imports importConfig) Provider {
	if imports.provider == "" {
		return ProviderKonnect
	}
	return imports.provider
}

func controlPlaneProperty(provider Provider) string {
	if provider == ProviderKongGateway {
		return ""
	}
	return "  control_plane_id = var.control_plane_id"
}

func resourceSuffix(provider Provider, parents map[string]string, lifecycle []string) string {
	suffix := generateParents(parents, provider) + controlPlaneProperty(provider) + generateLifecycle(lifecycle)
	if provider == ProviderKongGateway && suffix == "" {
		return "\n"
	}
	if provider == ProviderKongGateway {
		return "\n\n" + strings.TrimRight(suffix, "\n") + "\n"
	}
	return "\n\n" + suffix + "\n"
}

func generateResource(
	entityType,
	name string,
	entity map[string]any,
	parents map[string]string,
	imports importConfig,
	lifecycle []string,
) string {
	return generateResourceWithCustomizations(
		entityType,
		name,
		entity,
		parents,
		map[string]string{},
		imports,
		lifecycle,
		map[string][]string{},
	)
}

func generateResourceWithCustomizations(
	entityType,
	name string,
	entity map[string]any,
	parents map[string]string,
	customizations map[string]string,
	imports importConfig,
	lifecycle []string,
	oneOfFields map[string][]string,
) string {
	provider := providerForImport(imports)
	// Cache ID in case we need to use it for imports
	entityID := ""
	if entity["id"] != nil {
		entityID = entity["id"].(string)
	}

	// Populate parents with foreign keys as needed
	parentKeys := []string{"service", "route", "consumer", "upstream", "certificate", "consumer_group"}

	// Populate parents with foreign keys as needed
	for _, key := range parentKeys {
		if entity[key] != nil {
			// Switch on type of parent
			switch entity[key].(type) {
			case string:
				parents[key] = entity[key].(string)
			case map[string]interface{}:
				parents[key] = entity[key].(map[string]interface{})["name"].(string)
			default:
				panic(fmt.Sprintf("Unknown type for parent %s", key))
			}
		}
	}

	// List of keys to remove
	removeKeys := []string{
		"id",
	}

	// Build a map of entity types to keys
	entityTypeToKeys := map[string][]string{
		"gateway_service": {"routes", "plugins"},
		"gateway_route":   {"plugins", "service"},
		"gateway_plugin":  {"service", "route", "consumer"},
		"gateway_consumer": {
			"groups", "acls", "basicauth_credentials", "keyauth_credentials",
			"jwt_secrets", "hmacauth_credentials", "basicauth_credentials", "plugins",
		},
		"gateway_upstream":       {"targets"},
		"gateway_consumer_group": {"consumers", "plugins"},
		"gateway_certificate":    {"snis"},
	}

	if additionalKeys := entityTypeToKeys[entityType]; additionalKeys != nil {
		removeKeys = append(removeKeys, additionalKeys...)
	}

	// Remove keys that are not needed
	for _, k := range removeKeys {
		delete(entity, k)
	}

	isCustomPlugin := false
	var s string
	if entityType == "gateway_plugin" {
		// If `name` is not in availablePlugins, then it's a custom plugin and
		// we should use the plugin name as the resource name
		if !contains(availablePlugins, entity["name"].(string)) {
			isCustomPlugin = true
			if customizations == nil {
				customizations = map[string]string{}
			}
			customizations["config"] = "jsonencode"

			s = fmt.Sprintf(`
resource "%s" "%s" {
%s%s}
`,
				terraformResourceType(provider, "gateway_custom_plugin"),
				slugify(name),
				strings.TrimRight(output(entityType, entity, 1, true, "\n", customizations, oneOfFields), "\n"),
				resourceSuffix(provider, parents, lifecycle))

		} else {
			entityType = fmt.Sprintf("%s_%s", entityType, name)
			delete(entity, "name")
		}
	}

	// We don't need to prefix SNIs with the Cert name
	// Or routes with the service name
	if entityType != "gateway_sni" && entityType != "gateway_route" {
		for k := range parents {
			name = fmt.Sprintf("%s_%s", strings.ReplaceAll(parents[k], "-", "_"), name)
		}
	}

	if !isCustomPlugin {
		s = fmt.Sprintf(`
resource "%s" "%s" {
%s%s}
`,
			terraformResourceType(provider, entityType), slugify(name),
			strings.TrimRight(output(entityType, entity, 1, true, "\n", customizations, oneOfFields), "\n"),
			resourceSuffix(provider, parents, lifecycle))
	}

	// Generate imports
	if imports.controlPlaneID != nil && entityID != "" {
		entity["id"] = entityID
		importResourceType := entityType
		if isCustomPlugin {
			importResourceType = "gateway_custom_plugin"
		}
		s += generateImports(
			terraformResourceType(provider, importResourceType), name, imports.importValues, imports.controlPlaneID,
		)
	}

	return strings.TrimSpace(s) + "\n\n"
}

func generateRelationship(
	entityType string,
	name string,
	relations map[string]string,
	_ map[string]any, // 'entity' when TODO is resolved
	imports importConfig, // 'imports' when TODO is resolved
) string {
	provider := providerForImport(imports)
	// TODO: We don't support relationship importing in the provider yet
	// entityID := entity["id"].(string)

	s := fmt.Sprintf(`resource "%s" "%s" {`, terraformResourceType(provider, entityType), slugify(name))

	// Extract keys to iterate in a deterministic order
	keys := make([]string, 0, len(relations))
	for k := range relations {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	// Output each item in the relationship
	for _, k := range keys {
		s += fmt.Sprintf("\n"+`  %s_id = %s.%s.id`, k, terraformResourceType(provider, "gateway_"+k), slugify(relations[k]))
	}
	if controlPlane := controlPlaneProperty(provider); controlPlane != "" {
		s += "\n" + controlPlane
	}
	s += "\n}\n\n"

	// TODO: We don't support relationship importing in the provider yet
	/*
		│ Error: Not Implemented
		│
		│ No available import state operation is available for resource gateway_consumer_group_member.
	*/
	//if imports.controlPlaneID != nil {
	//	entity["id"] = entityID
	//	s += generateImports(entityType, name, entity, imports.importValues, imports.controlPlaneID) + "\n\n"
	//}

	return s
}

func generateImports(
	entityType string,
	name string,
	keysFromEntity map[string]*string,
	cpID *string,
) string {
	if len(keysFromEntity) == 0 {
		return "\n"
	}

	return fmt.Sprintf("\n"+`import {
  to = %s.%s
  id = "%s"
}`, entityType, slugify(name), generateImportKeys(keysFromEntity, cpID))
}

type importKeys struct {
	keyValues      map[string]*string `json:"-"`
	controlPlaneID *string            `json:"-"`
}

func (i importKeys) Marshal() (string, error) {
	keys := make([]string, 0, len(i.keyValues))
	for k := range i.keyValues {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var sb strings.Builder
	if err := sb.WriteByte('{'); err != nil {
		return "", err
	}
	for _, k := range keys {
		_, err := fmt.Fprintf(&sb, `\"%s\": \"%s\", `, k, *i.keyValues[k])
		if err != nil {
			return "", err
		}
	}

	_, err := fmt.Fprintf(&sb, `\"control_plane_id\": \"%s\"`, *i.controlPlaneID)
	if err != nil {
		return "", err
	}

	if err := sb.WriteByte('}'); err != nil {
		return "", err
	}

	return sb.String(), nil
}

func generateImportKeys(keys map[string]*string, cpID *string) string {
	if len(keys) == 0 {
		return ""
	}

	importKeys := importKeys{
		keyValues:      keys,
		controlPlaneID: cpID,
	}

	s, err := importKeys.Marshal()
	if err != nil {
		panic(err)
	}
	return s
}

func generateLifecycle(lifecycle []string) string {
	if len(lifecycle) == 0 {
		return ""
	}

	s := `
  lifecycle {
    ignore_changes = [`
	for _, l := range lifecycle {
		s += "\n      " + l + ","
	}
	s = strings.TrimRight(s, ",")

	s += `
    ]
  }
`

	return s
}

func generateParents(parents map[string]string, provider ...Provider) string {
	if len(parents) == 0 {
		return ""
	}
	selectedProvider := ProviderKonnect
	if len(provider) > 0 {
		selectedProvider = provider[0]
	}

	result := make([]string, 0, len(parents))
	for k, v := range parents {
		// Parents must be referenced by the same name their resource was declared with
		v = slugify(strings.ReplaceAll(v, "-", "_"))
		// if parent ends with _id, use it as-is
		if strings.HasSuffix(k, "_id") {
			result = append(result, fmt.Sprintf(`  %s = %s.%s.id`, k,
				terraformResourceType(selectedProvider, "gateway_"+strings.TrimSuffix(k, "_id")), v)+"\n")
			continue
		}
		result = append(result, fmt.Sprintf(`  %s = {
    id = %s.%s.id
  }`+"\n", k, terraformResourceType(selectedProvider, "gateway_"+k), v))
	}

	return strings.Join(result, "\n") + "\n"
}

// Output function that handles the dynamic data
func output(
	entityType string,
	object map[string]interface{},
	depth int,
	isRoot bool,
	eol string,
	customizations map[string]string,
	oneOfFields map[string][]string,
) string {
	var result []string

	// Loop through object in order of keys
	keys := make([]string, 0)
	for k := range object {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	// If there are any oneOfs, prioritise those first
	var prioritizedKeys []string
	for k := range oneOfFields {
		if _, exists := object[k]; exists {
			prioritizedKeys = append(prioritizedKeys, k)
		}
	}

	// Move the most common keys to the front
	for _, k := range []string{"enabled", "name", "username"} {
		if _, exists := object[k]; exists {
			prioritizedKeys = append(prioritizedKeys, k)
		}
	}

	// Append the rest of the keys
	for _, k := range keys {
		if contains(prioritizedKeys, k) {
			continue
		}
		if k != "name" && k != "enabled" {
			prioritizedKeys = append(prioritizedKeys, k)
		}
	}
	keys = prioritizedKeys

	for _, k := range keys {
		v := object[k]

		// TODO: Remove this once deck dump doesn't export nil values
		if v == nil {
			continue
		}

		switch v := v.(type) {
		case map[string]interface{}:
			result = append(result, outputHash(entityType, k, v, depth, isRoot, eol, customizations, oneOfFields))
		case []interface{}:
			result = append(result, outputList(entityType, k, v, depth))
		default:
			if oneOfFields[k] != nil {
				snakeCaseKey := strings.ReplaceAll(strings.ToLower(v.(string)), "-", "_")
				childFields := map[string]interface{}{}
				for _, child := range oneOfFields[k] {
					childFields[child] = object[child]
					object[child] = nil
				}

				result = append(result, outputHash(
					entityType,
					snakeCaseKey,
					childFields,
					depth,
					true,
					eol,
					customizations,
					oneOfFields,
				))

			} else {
				// An attribute value, heredocs included, must start on the same line as its key
				value := strings.TrimLeft(quote(v), "\n")
				result = append(result, line(fmt.Sprintf("%s = %s", quoteKey(k), value), depth, eol))
			}
		}
	}
	return strings.Join(result, "")
}

// Handles rendering a map (hash) in Go
func outputHash(
	entityType string,
	key string,
	input map[string]interface{},
	depth int,
	isRoot bool,
	eol string,
	customizations map[string]string,
	oneOfFields map[string][]string,
) string {
	s := ""
	if !isRoot {
		s += "\n"
	}

	custom := customizations[key]

	if custom != "" {
		s += line(fmt.Sprintf("%s = %s({", quoteKey(key), custom), depth, eol)
	} else {
		s += line(fmt.Sprintf("%s = {", quoteKey(key)), depth, eol)
	}

	s += output(entityType, input, depth+1, true, eol, customizations, oneOfFields)

	if custom != "" {
		s += line("})", depth, eol)
	} else {
		s += line("}", depth, eol)
	}
	return s
}

// Handles rendering a map within a list in Go
func outputHashInList(entityType string, input map[string]interface{}, depth int) string {
	s := "\n"
	s += line("{", depth+1, "\n")
	s += output(entityType, input, depth+2, false, "\n", map[string]string{}, map[string][]string{})
	s += line("},", depth+1, "\n")
	return s
}

// Handles rendering a list (array) in Go
func outputList(entityType string, key string, input []interface{}, depth int) string {
	s := line(fmt.Sprintf("%s = [", quoteKey(key)), depth, "")
	for _, v := range input {
		switch v := v.(type) {
		case map[string]interface{}:
			s += outputHashInList(entityType, v, depth)
		default:
			s += fmt.Sprintf("%s, ", quote(v))
		}
	}
	s = strings.TrimRight(s, ", ")
	s += endList(input, depth)
	return s
}

// Ends a list rendering in Go
func endList(input []interface{}, depth int) string {
	if len(input) == 0 {
		return "]\n"
	}
	lastLine := line("]", depth, "\n")
	if _, ok := input[len(input)-1].(map[string]interface{}); ok {
		return lastLine
	}
	return strings.TrimLeft(lastLine, " ")
}

// Formats a line with proper indentation and end-of-line characters
func line(input string, depth int, eol string) string {
	return strings.Repeat("  ", depth) + input + eol
}

// Escape sequences are based on
// https://developer.hashicorp.com/terraform/language/expressions/strings#escape-sequences
var (
	templateEscaper = strings.NewReplacer("${", "$${", "%{", "%%{")
	stringEscaper   = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "${", "$${", "%{", "%%{")
)

// Map keys are only valid without quotes when they are identifiers
var identifierRegex = regexp.MustCompile(`^[\p{L}_][\p{L}\p{Nd}_-]*$`)

// Quotes a map key if it can't be used as a bare identifier
func quoteKey(key string) string {
	if identifierRegex.MatchString(key) {
		return key
	}
	return quote(key)
}

// Properly quotes a value based on its type
func quote(input interface{}) string {
	switch v := input.(type) {
	case nil:
		return ""
	case bool, int, float64:
		return fmt.Sprintf("%v", v)
	case string:
		if strings.Contains(v, "\n") {
			// Heredocs have no backslash escapes, only templates are interpreted
			return fmt.Sprintf("\n<<EOF\n%s\nEOF\n", templateEscaper.Replace(strings.TrimRight(v, "\n")))
		}
		return fmt.Sprintf("\"%s\"", stringEscaper.Replace(v))
	default:
		return fmt.Sprintf("\"%v\"", v)
	}
}

// contains checks if a slice contains a specific element
func contains(slice []string, item string) bool {
	for _, v := range slice {
		if v == item {
			return true
		}
	}
	return false
}

// This is a helper function used to convert characters not supported by terraform into underscores
func keepRuneUnicode(r rune) rune {
	if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
		return r
	}
	return '_'
}

// slugify converts a string into a slug using underscores.
// This replaces all characters that are not letters, numbers, dashes or underscores
// based on https://developer.hashicorp.com/terraform/language/syntax/configuration#identifiers
func slugify(input string) string {
	slug := strings.Map(keepRuneUnicode, input)

	// Remove any consecutive underscores
	for strings.Contains(slug, "__") {
		slug = strings.ReplaceAll(slug, "__", "_")
	}

	// Trim leading and trailing underscores
	slug = strings.Trim(slug, "_")

	return slug
}
