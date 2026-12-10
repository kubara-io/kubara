package explain

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
)

// Format renders a resolved Target in kubectl-explain style, enriched with OpenAPI v3
// constraints and CEL validation messages declared in the CRD.
func Format(target *Target) string {
	var b strings.Builder

	fmt.Fprintf(&b, "GROUP:      %s\n", target.Resource.Group)
	fmt.Fprintf(&b, "KIND:       %s\n", target.Resource.Kind)
	fmt.Fprintf(&b, "VERSION:    %s\n\n", target.Version.Name)

	typeLabel := formatType(target.Schema)
	if len(target.FieldPath) == 0 {
		fmt.Fprintf(&b, "RESOURCE: %s <%s>\n\n", target.Resource.Kind, typeLabel)
	} else {
		fieldName := target.FieldPath[len(target.FieldPath)-1]
		reqSuffix := ""
		if target.Required {
			reqSuffix = " -required-"
		}
		fmt.Fprintf(&b, "FIELD: %s <%s>%s\n\n", fieldName, typeLabel, reqSuffix)
	}

	b.WriteString("DESCRIPTION:\n")
	writeIndented(&b, descriptionOrEmpty(target.Schema.Description), "    ")
	b.WriteByte('\n')

	constraints := collectConstraints(target.Schema)
	if len(constraints) > 0 {
		b.WriteString("\nCONSTRAINTS:\n")
		for _, c := range constraints {
			fmt.Fprintf(&b, "    %s\n", c)
		}
	}

	validations := collectValidations(target.Schema)
	if len(validations) > 0 {
		b.WriteString("\nVALIDATIONS:\n")
		for _, msg := range validations {
			fmt.Fprintf(&b, "    - %s\n", msg)
		}
	}

	container := childContainer(target.Schema)
	if len(container.Properties) > 0 {
		b.WriteString("\nFIELDS:\n")
		keys := sortedKeys(container.Properties)
		for i, key := range keys {
			prop := container.Properties[key]
			reqSuffix := ""
			if slices.Contains(container.Required, key) {
				reqSuffix = " -required-"
			}
			fmt.Fprintf(&b, "  %s\t<%s>%s\n", key, formatType(&prop), reqSuffix)
			writeIndented(&b, descriptionOrEmpty(prop.Description), "    ")
			b.WriteByte('\n')

			if childConstraints := collectConstraints(&prop); len(childConstraints) > 0 {
				fmt.Fprintf(&b, "    %s\n", strings.Join(childConstraints, " | "))
			}

			if i < len(keys)-1 {
				b.WriteByte('\n')
			}
		}
	}

	return b.String()
}

func formatType(schema *apiextensionsv1.JSONSchemaProps) string {
	if schema == nil {
		return "any"
	}

	switch schema.Type {
	case "object":
		if len(schema.Properties) == 0 && schema.AdditionalProperties != nil && schema.AdditionalProperties.Schema != nil {
			return "map[string]" + formatType(schema.AdditionalProperties.Schema)
		}
		return "Object"
	case "array":
		if schema.Items != nil && schema.Items.Schema != nil {
			return "[]" + formatType(schema.Items.Schema)
		}
		return "[]any"
	case "":
		if len(schema.Properties) > 0 {
			return "Object"
		}
		return "any"
	default:
		return schema.Type
	}
}

func descriptionOrEmpty(desc string) string {
	trimmed := strings.TrimSpace(desc)
	if trimmed == "" {
		return "<empty>"
	}
	return trimmed
}

func writeIndented(b *strings.Builder, text string, indent string) {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		if line != "" {
			b.WriteString(indent)
			b.WriteString(line)
		}
	}
}

func collectConstraints(schema *apiextensionsv1.JSONSchemaProps) []string {
	if schema == nil {
		return nil
	}

	var out []string
	if schema.Default != nil && len(schema.Default.Raw) > 0 {
		out = append(out, "Default: "+formatJSONScalar(schema.Default.Raw))
	}
	if len(schema.Enum) > 0 {
		vals := make([]string, 0, len(schema.Enum))
		for _, item := range schema.Enum {
			vals = append(vals, formatJSONScalar(item.Raw))
		}
		out = append(out, "Enum: "+strings.Join(vals, ", "))
	}
	if schema.Format != "" {
		out = append(out, "Format: "+schema.Format)
	}
	if schema.Pattern != "" {
		out = append(out, "Pattern: "+schema.Pattern)
	}
	if schema.MinLength != nil {
		out = append(out, "MinLength: "+strconv.FormatInt(*schema.MinLength, 10))
	}
	if schema.MaxLength != nil {
		out = append(out, "MaxLength: "+strconv.FormatInt(*schema.MaxLength, 10))
	}
	if schema.Minimum != nil {
		out = append(out, "Minimum: "+strconv.FormatFloat(*schema.Minimum, 'f', -1, 64))
	}
	if schema.Maximum != nil {
		out = append(out, "Maximum: "+strconv.FormatFloat(*schema.Maximum, 'f', -1, 64))
	}
	if schema.MinItems != nil {
		out = append(out, "MinItems: "+strconv.FormatInt(*schema.MinItems, 10))
	}
	if schema.MaxItems != nil {
		out = append(out, "MaxItems: "+strconv.FormatInt(*schema.MaxItems, 10))
	}
	if schema.XListType != nil && *schema.XListType != "" {
		listInfo := "ListType: " + *schema.XListType
		if len(schema.XListMapKeys) > 0 {
			listInfo += " (keys: " + strings.Join(schema.XListMapKeys, ", ") + ")"
		}
		out = append(out, listInfo)
	} else if len(schema.XListMapKeys) > 0 {
		out = append(out, "ListMapKeys: "+strings.Join(schema.XListMapKeys, ", "))
	}
	if schema.XPreserveUnknownFields != nil && *schema.XPreserveUnknownFields {
		out = append(out, "PreserveUnknownFields: true (accepts arbitrary fields)")
	}
	return out
}

func collectValidations(schema *apiextensionsv1.JSONSchemaProps) []string {
	if schema == nil {
		return nil
	}

	var rules apiextensionsv1.ValidationRules
	rules = append(rules, schema.XValidations...)
	if container := childContainer(schema); container != schema {
		rules = append(rules, container.XValidations...)
	}

	out := make([]string, 0, len(rules))
	for _, r := range rules {
		msg := strings.TrimSpace(r.Message)
		if msg == "" {
			msg = strings.TrimSpace(r.Rule)
		}
		if msg != "" {
			out = append(out, msg)
		}
	}
	return out
}

func formatJSONScalar(raw []byte) string {
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return str
	}
	return strings.TrimSpace(string(raw))
}
