package mcp

import (
	"encoding/json"
	"testing"
)

// tools() must emit JSON Schema that JSON-RPC clients (e.g. Codex) accept.
// The reported breakage was three shapes: required serialized as null for
// tools with no required params, properties serialized as null when no params
// exist, and array items serialized as a bare string instead of a Schema
// object. Every tool's schema is validated here through a JSON round-trip,
// which is exactly the payload a client receives.
func TestToolInputSchemasAreValidJSONSchema(t *testing.T) {
	listed := tools()
	if len(listed) == 0 {
		t.Fatal("tools() returned no tools")
	}
	for _, tool := range listed {
		name, _ := tool["name"].(string)

		rawSchema, ok := tool["inputSchema"]
		if !ok {
			t.Fatalf("tool %s has no inputSchema", name)
		}
		encoded, err := json.Marshal(rawSchema)
		if err != nil {
			t.Fatalf("tool %s inputSchema does not marshal: %v", name, err)
		}
		var schema map[string]interface{}
		if err := json.Unmarshal(encoded, &schema); err != nil {
			t.Fatalf("tool %s inputSchema is not a JSON object: %v", name, err)
		}

		if schema["type"] != "object" {
			t.Fatalf("tool %s inputSchema.type = %v, want \"object\"", name, schema["type"])
		}

		props, ok := schema["properties"]
		if !ok {
			t.Fatalf("tool %s inputSchema has no properties key", name)
		}
		propsMap, ok := props.(map[string]interface{})
		if !ok || props == nil {
			t.Fatalf("tool %s inputSchema.properties is not an object: %T", name, props)
		}

		req, ok := schema["required"]
		if !ok {
			t.Fatalf("tool %s inputSchema has no required key", name)
		}
		if _, ok := req.([]interface{}); !ok || req == nil {
			t.Fatalf("tool %s inputSchema.required is not an array: %T", name, req)
		}

		// Each property value is a Schema object; array items must be a Schema
		// object too, never a bare string.
		for propName, propRaw := range propsMap {
			prop, ok := propRaw.(map[string]interface{})
			if !ok || prop == nil {
				t.Fatalf("tool %s property %q is not an object: %T", name, propName, propRaw)
			}
			if itemsRaw, hasItems := prop["items"]; hasItems {
				if _, ok := itemsRaw.(map[string]interface{}); !ok || itemsRaw == nil {
					t.Fatalf("tool %s property %q items is not a Schema object: %T", name, propName, itemsRaw)
				}
			}
		}
	}
}

// Regression guard for the exact tools named in the issue: their inputSchema
// must be present with an object properties and an array (non-null) required,
// checked on the raw Go values the closure returns.
func TestReportedToolsHaveValidInputSchemas(t *testing.T) {
	byName := map[string]map[string]interface{}{}
	for _, tool := range tools() {
		name, _ := tool["name"].(string)
		byName[name] = tool
	}

	for _, name := range []string{
		"postdare_go.list_projects",
		"postdare_go.list_deploy_tasks",
		"postdare_go.list_boards",
		"postdare_go.create_issue",
		"postdare_go.update_issue",
	} {
		tool, ok := byName[name]
		if !ok {
			t.Fatalf("tool %s not found", name)
		}
		schema, ok := tool["inputSchema"].(map[string]interface{})
		if !ok {
			t.Fatalf("tool %s inputSchema is not a map: %T", name, tool["inputSchema"])
		}
		if props, ok := schema["properties"].(map[string]interface{}); !ok || props == nil {
			t.Fatalf("tool %s inputSchema.properties is not an object: %T", name, schema["properties"])
		}
		if req, ok := schema["required"].([]string); !ok || req == nil {
			t.Fatalf("tool %s inputSchema.required is not an array: %T", name, schema["required"])
		}
		// create_issue/update_issue carry a labels array; its items must be a
		// Schema object ({"type":"string"}), not the string "string".
		if labelsRaw, exists := schema["properties"].(map[string]interface{})["labels"]; exists {
			labels, ok := labelsRaw.(map[string]interface{})
			if !ok || labels == nil {
				t.Fatalf("tool %s labels is not an object: %T", name, labelsRaw)
			}
			if itemsRaw, hasItems := labels["items"]; hasItems {
				if _, ok := itemsRaw.(map[string]interface{}); !ok || itemsRaw == nil {
					t.Fatalf("tool %s labels.items is not a Schema object: %T", name, itemsRaw)
				}
			}
		}
	}
}
