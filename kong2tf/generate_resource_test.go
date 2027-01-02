package kong2tf

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGenerateComplexLayout(t *testing.T) {
	jsonInput := `{
		"field1": "basic_string",
		"field2": ["list", "of", "strings"],
		"field3": {
			"nested_field1": "nested_string",
			"nested_field2": ["list", "of", "nested", "strings"],
			"nested_field3": {
				"nested_nested_field1": "nested_nested_string",
				"nested_nested_field2": ["list", "of", "nested", "nested", "strings"],
				"nested_nested_field3": {
					"nested_nested_nested_field1": "nested_nested_nested_string"
				}
			}
		},
		"field4": [],
		"field5": "Multi\nline\nstring",
		"field6": ["Multi\nline\nstring", "Multi\nline\nstring"]
	}`

	var entity map[string]any
	err := json.Unmarshal([]byte(jsonInput), &entity)
	require.NoError(t, err)

	expected := `resource "konnect_entity_type" "some_service_name" {
  field1 = "basic_string"
  field2 = ["list", "of", "strings"]
  field3 = {
	nested_field1 = "nested_string"
	nested_field2 = ["list", "of", "nested", "strings"]
	nested_field3 = {
	  nested_nested_field1 = "nested_nested_string"
	  nested_nested_field2 = ["list", "of", "nested", "nested", "strings"]
	  nested_nested_field3 = {
		nested_nested_nested_field1 = "nested_nested_nested_string"
	  }
	}
  }
  field4 = []
  field5 = 
    <<EOF
    Multi
	line
	string
    EOF
  field6 = [
    <<EOF
	Multi
	line
	string
	EOF
	,
	<<EOF
	Multi
	line
	string
	EOF
	]

  service = {
	id = konnect_gateway_service.some_service.id
  }
  control_plane_id = var.control_plane_id
}
`

	result := generateResource("entity_type", "name", entity, map[string]string{
		"service": "some_service",
	}, importConfig{
		controlPlaneID: new(string),
		importValues:   map[string]*string{},
	}, []string{})

	require.Equal(t, strings.Fields(expected), strings.Fields(result))
}

func TestGenerateResourceWithoutParent(t *testing.T) {
	entity := map[string]any{
		"field1": "value1",
		"field2": "value2",
	}
	parents := map[string]string{}

	expected := `resource "konnect_entity_type" "name" {
	field1 = "value1"
	field2 = "value2"

	control_plane_id = var.control_plane_id
}
`

	result := generateResource("entity_type", "name", entity, parents, importConfig{
		controlPlaneID: new(string),
		importValues:   map[string]*string{},
	}, []string{})
	require.Equal(t, strings.Fields(expected), strings.Fields(result))
}

func TestGenerateResourceWithParent(t *testing.T) {
	entity := map[string]any{
		"field1": "value1",
		"field2": "value2",
	}
	parents := map[string]string{
		"parent1": "parent_value1",
	}

	expected := `resource "konnect_entity_type" "parent_value1_name" {
	field1 = "value1"
	field2 = "value2"

	parent1 = {
		id = konnect_gateway_parent1.parent_value1.id
	}
	control_plane_id = var.control_plane_id
}
`

	result := generateResource("entity_type", "name", entity, parents, importConfig{
		controlPlaneID: new(string),
		importValues:   map[string]*string{},
	}, []string{})
	require.Equal(t, strings.Fields(expected), strings.Fields(result))
}

func TestGenerateRelationship(t *testing.T) {
	entity := map[string]any{
		"field1": "value1",
		"field2": "value2",
	}

	relations := map[string]string{
		"relation1": "relation_value1",
		"relation2": "relation_value2",
	}

	expected := `resource "konnect_entity_type" "name" {
	relation1_id = konnect_gateway_relation1.relation_value1.id
	relation2_id = konnect_gateway_relation2.relation_value2.id
	control_plane_id = var.control_plane_id
}
`

	result := generateRelationship("entity_type", "name", relations, entity, importConfig{
		controlPlaneID: new(string),
		importValues:   map[string]*string{},
	})
	require.Equal(t, strings.Fields(expected), strings.Fields(result))
}

func TestLifecycle(t *testing.T) {
	entity := map[string]any{
		"field1": "value1",
		"field2": "value2",
	}

	expected := `resource "konnect_entity_type" "name" {
  field1 = "value1"
  field2 = "value2"

  control_plane_id = var.control_plane_id
  lifecycle {
    ignore_changes = [
      ignore_this_one
    ]
  }

}
`

	result := generateResource("entity_type", "name", entity, map[string]string{}, importConfig{
		controlPlaneID: new(string),
		importValues:   map[string]*string{},
	}, []string{
		"ignore_this_one",
	})
	require.Equal(t, strings.Fields(expected), strings.Fields(result))
}

func TestImports(t *testing.T) {
	jsonInput := `{
		"id": "some_id",
		"field1": "basic_string",
		"field2": {
			"nested": "subkey"
		}
	}`

	var entity map[string]any
	err := json.Unmarshal([]byte(jsonInput), &entity)
	require.NoError(t, err)

	expected := `resource "konnect_entity_type" "name" {
  field1 = "basic_string"
  field2 = {
    nested = "subkey"
  }

  control_plane_id = var.control_plane_id
}

import {
  to = konnect_entity_type.name
  id = "{\"field2_nested\": \"subkey\", \"id\": \"some_id\", \"control_plane_id\": \"abc-123\"}"
}

`

	cpID := new(string)
	*cpID = "abc-123"

	result := generateResource("entity_type", "name", entity, map[string]string{}, importConfig{
		controlPlaneID: cpID,
		importValues: map[string]*string{
			"id":            func() *string { s := "some_id"; return &s }(),
			"field2_nested": func() *string { s := "subkey"; return &s }(),
		},
	}, []string{})
	require.Equal(t, expected, result)
}

func TestImportTargetMatchesResourceName(t *testing.T) {
	cpID := "abc-123"
	id := "some_id"

	result := generateResource("gateway_service", "my.service", map[string]any{
		"id":   id,
		"name": "my.service",
	}, map[string]string{}, importConfig{
		controlPlaneID: &cpID,
		importValues:   map[string]*string{"id": &id},
	}, []string{})

	require.Contains(t, result, `resource "konnect_gateway_service" "my_service" {`)
	require.Contains(t, result, "  to = konnect_gateway_service.my_service\n")
}

func TestQuote(t *testing.T) {
	tests := []struct {
		name     string
		input    any
		expected string
	}{
		{"empty", "", `""`},
		{"plain", "value", `"value"`},
		{"double quotes", `say "hi"`, `"say \"hi\""`},
		{"backslash", `~/\d+$`, `"~/\\d+$"`},
		{"escaped quote", `a\"b`, `"a\\\"b"`},
		{"templates", "${foo} %{bar}", `"$${foo} %%{bar}"`},
		{"already doubled template", "$${foo}", `"$$${foo}"`},
		{"lone template characters", "$ % {}", `"$ % {}"`},
		{"multi-line", "\\d \"x\"\n${foo} %{bar}\n", "\n<<EOF\n\\d \"x\"\n$${foo} %%{bar}\nEOF\n"},
		{"bool", true, "true"},
		{"number", float64(80), "80"},
		{"nil", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.expected, quote(tt.input))
		})
	}
}

// Compares the exact text, because an attribute value must start on the same line as its key
func TestMultilineAttribute(t *testing.T) {
	result := generateResource("gateway_certificate", "my-cert", map[string]any{
		"cert": "line 1\nline 2\n",
		"key":  "single line",
	}, map[string]string{}, importConfig{}, []string{})

	require.Contains(t, result, "  cert = <<EOF\nline 1\nline 2\nEOF\n")
	require.Contains(t, result, "  key = \"single line\"\n")
}

func TestCustomPlugin(t *testing.T) {
	jsonInput := `{
		"name": "my-header",
		"config": {
			"nested": "subkey"
		}
	}`

	var entity map[string]any
	err := json.Unmarshal([]byte(jsonInput), &entity)
	require.NoError(t, err)

	expected := `resource "konnect_gateway_custom_plugin" "my-header" {
  name = "my-header"
  config = jsonencode({
    nested = "subkey"
  })

  control_plane_id = var.control_plane_id
}

`

	cpID := new(string)
	*cpID = "abc-123"

	result := generateResource("gateway_plugin", "my-header", entity, map[string]string{}, importConfig{
		controlPlaneID: cpID,
	}, []string{})
	require.Equal(t, expected, result)
}

func TestBuiltInPlugin(t *testing.T) {
	jsonInput := `{
		"name": "basic-auth",
		"config": {
			"hide_credentials": true
		}
	}`

	var entity map[string]any
	err := json.Unmarshal([]byte(jsonInput), &entity)
	require.NoError(t, err)

	expected := `resource "konnect_gateway_plugin_basic-auth" "basic-auth" {
  config = {
    hide_credentials = true
  }

  control_plane_id = var.control_plane_id
}

`

	cpID := new(string)
	*cpID = "abc-123"

	result := generateResource("gateway_plugin", "basic-auth", entity, map[string]string{}, importConfig{
		controlPlaneID: cpID,
	}, []string{})
	require.Equal(t, expected, result)
}

func TestKongGatewayResourceTypes(t *testing.T) {
	providerImports := func() importConfig {
		return importConfig{provider: ProviderKongGateway}
	}

	t.Run("normal resource", func(t *testing.T) {
		result := generateResource("gateway_service", "service", map[string]any{
			"host": "example.com",
		}, map[string]string{}, providerImports(), nil)

		require.Contains(t, result, `resource "kong-gateway_service" "service"`)
		require.NotContains(t, result, "control_plane_id")
		require.NotContains(t, result, "\n\n}\n")
	})

	t.Run("parent and scalar id references", func(t *testing.T) {
		result := generateResource("gateway_route", "route", map[string]any{
			"service": "service",
		}, map[string]string{
			"service":     "service",
			"consumer_id": "consumer",
		}, providerImports(), nil)

		require.Contains(t, result, "kong-gateway_service.service.id")
		require.Contains(t, result, "kong-gateway_consumer.consumer.id")
		require.NotContains(t, result, "konnect_")
		require.NotContains(t, result, "kong-gateway_gateway_")
		require.NotContains(t, result, "control_plane_id")
	})

	t.Run("relationship", func(t *testing.T) {
		result := generateRelationship("gateway_consumer_group_member", "group_consumer", map[string]string{
			"consumer":       "consumer",
			"consumer_group": "group",
		}, nil, providerImports())

		require.Contains(t, result, `resource "kong-gateway_consumer_group_member"`)
		require.Contains(t, result, "kong-gateway_consumer.consumer.id")
		require.Contains(t, result, "kong-gateway_consumer_group.group.id")
		require.NotContains(t, result, "control_plane_id")
	})

	t.Run("built-in plugin", func(t *testing.T) {
		result := generateResource("gateway_plugin", "basic-auth", map[string]any{
			"name": "basic-auth",
		}, map[string]string{}, providerImports(), nil)

		require.Contains(t, result, `resource "kong-gateway_plugin_basic-auth"`)
		require.NotContains(t, result, "control_plane_id")
	})

	t.Run("custom plugin", func(t *testing.T) {
		result := generateResource("gateway_plugin", "my-header", map[string]any{
			"name": "my-header",
		}, map[string]string{}, providerImports(), nil)

		require.Contains(t, result, `resource "kong-gateway_custom_plugin"`)
		require.NotContains(t, result, "control_plane_id")
	})
}
