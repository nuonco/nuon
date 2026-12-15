package cloudformation

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const MarketplaceInputSecretKeyPrefix = "input_"

var nonAlnumSplitPattern = regexp.MustCompile(`[^A-Za-z0-9]+`)

func MarketplaceInputSecretKey(inputName string) string {
	return MarketplaceInputSecretKeyPrefix + inputName
}

func SanitizeNestedStackLogicalID(name string) string {
	return sanitizeLogicalID(name)
}

func NestedStackSecretParameters(rootTemplateJSON []byte) (map[string][]string, error) {
	var doc map[string]any
	if err := json.Unmarshal(rootTemplateJSON, &doc); err != nil {
		return nil, err
	}
	resources, _ := doc["Resources"].(map[string]any)
	out := map[string][]string{}
	for logicalID, raw := range resources {
		rsrc, ok := raw.(map[string]any)
		if !ok || rsrc["Type"] != "AWS::CloudFormation::Stack" {
			continue
		}
		props, _ := rsrc["Properties"].(map[string]any)
		params, _ := props["Parameters"].(map[string]any)
		for paramName, val := range params {
			if containsDynamicSecretResolve(val) {
				out[logicalID] = append(out[logicalID], paramName)
			}
		}
		if len(out[logicalID]) > 0 {
			sort.Strings(out[logicalID])
		}
	}
	return out, nil
}

func containsDynamicSecretResolve(v any) bool {
	switch node := v.(type) {
	case string:
		return strings.Contains(node, "{{resolve:secretsmanager:")
	case []any:
		for _, elem := range node {
			if containsDynamicSecretResolve(elem) {
				return true
			}
		}
	case map[string]any:
		for _, val := range node {
			if containsDynamicSecretResolve(val) {
				return true
			}
		}
	}
	return false
}

func ValidateNestedTemplateSecretParams(nestedName string, templateBytes []byte, secretParams []string) error {
	if len(secretParams) == 0 {
		return nil
	}
	var root yaml.Node
	if err := yaml.Unmarshal(templateBytes, &root); err != nil {
		return fmt.Errorf("parse nested template %s: %w", nestedName, err)
	}
	if len(root.Content) == 0 {
		return nil
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil
	}

	forbiddenSections := map[string]bool{
		"Conditions": true,
		"Outputs":    true,
		"Metadata":   true,
		"Rules":      true,
		"Mappings":   true,
	}

	for i := 0; i+1 < len(doc.Content); i += 2 {
		secKey := doc.Content[i].Value
		if !forbiddenSections[secKey] {
			continue
		}
		secNode := doc.Content[i+1]
		for _, param := range secretParams {
			if yamlNodeReferencesParam(secNode, param) {
				return fmt.Errorf(
					"nested template %q %s references secret-backed parameter %q, which CloudFormation cannot resolve from Secrets Manager there",
					nestedName, secKey, param,
				)
			}
		}
	}
	return nil
}

func yamlNodeReferencesParam(node *yaml.Node, param string) bool {
	if node == nil {
		return false
	}
	switch node.Tag {
	case "!Ref":
		if strings.TrimSpace(node.Value) == param {
			return true
		}
	case "!Sub":
		if subYAMLNodeUsesParam(node, param) {
			return true
		}
	}

	switch node.Kind {
	case yaml.SequenceNode:
		for _, child := range node.Content {
			if yamlNodeReferencesParam(child, param) {
				return true
			}
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			k := node.Content[i].Value
			v := node.Content[i+1]
			if k == "Ref" && v.Kind == yaml.ScalarNode && strings.TrimSpace(v.Value) == param {
				return true
			}
			if k == "Fn::Sub" && subYAMLNodeUsesParam(v, param) {
				return true
			}
			if yamlNodeReferencesParam(v, param) {
				return true
			}
		}
	}
	return false
}

func subYAMLNodeUsesParam(node *yaml.Node, param string) bool {
	token := "${" + param + "}"
	switch node.Kind {
	case yaml.ScalarNode:
		return strings.Contains(node.Value, token)
	case yaml.SequenceNode:
		if len(node.Content) == 0 {
			return false
		}
		pattern := node.Content[0].Value
		if len(node.Content) > 1 && node.Content[1].Kind == yaml.MappingNode {
			vars := node.Content[1]
			for i := 0; i+1 < len(vars.Content); i += 2 {
				varKey := vars.Content[i].Value
				varVal := vars.Content[i+1]
				if yamlNodeReferencesParam(varVal, param) {
					return true
				}
				if varKey == param {
					return false
				}
			}
		}
		return strings.Contains(pattern, token)
	}
	return false
}
