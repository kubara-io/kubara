package explain

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
)

// Target represents a resolved CRD resource or nested field ready to be formatted.
type Target struct {
	Resource  *Resource
	Version   *VersionSchema
	FieldPath []string
	Schema    *apiextensionsv1.JSONSchemaProps
	Required  bool
}

// ParsePath parses an optional dotted path into a Resource and its nested field segments.
// A leading segment matching any registered resource alias (kind, singular, plural, shortName)
// selects that resource; otherwise the default resource is used.
func (r *Registry) ParsePath(rawPath string) (*Resource, []string, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return r.DefaultResource(), nil, nil
	}

	segments := strings.Split(trimmed, ".")
	for _, seg := range segments {
		if seg == "" {
			return nil, nil, fmt.Errorf("invalid field path %q: empty path segment", rawPath)
		}
	}

	if res, ok := r.LookupResource(segments[0]); ok {
		if len(segments) == 1 {
			return res, nil, nil
		}
		return res, segments[1:], nil
	}

	return r.DefaultResource(), segments, nil
}

// Resolve walks fieldSegments starting at the root schema of ver and returns the resolved Target.
func Resolve(res *Resource, ver *VersionSchema, fieldSegments []string) (*Target, error) {
	cur := ver.Schema
	required := false

	for i, seg := range fieldSegments {
		container := childContainer(cur)
		parentLabel := res.Kind
		if i > 0 {
			parentLabel = strings.Join(fieldSegments[:i], ".")
		}

		if len(container.Properties) == 0 {
			if container.XPreserveUnknownFields != nil && *container.XPreserveUnknownFields {
				return nil, fmt.Errorf("field %q is schemaless (accepts arbitrary fields) and has no fixed child field %q", parentLabel, seg)
			}
			return nil, fmt.Errorf("field %q (type %s) has no child fields; cannot resolve %q", parentLabel, formatType(cur), seg)
		}

		prop, ok := container.Properties[seg]
		if !ok {
			available := sortedKeys(container.Properties)
			return nil, fmt.Errorf(
				"field %q does not exist on %s (available fields: %s)",
				seg,
				parentLabel,
				strings.Join(available, ", "),
			)
		}

		propCopy := prop
		required = slices.Contains(container.Required, seg)
		cur = &propCopy
	}

	return &Target{
		Resource:  res,
		Version:   ver,
		FieldPath: fieldSegments,
		Schema:    cur,
		Required:  required,
	}, nil
}

func childContainer(schema *apiextensionsv1.JSONSchemaProps) *apiextensionsv1.JSONSchemaProps {
	if schema == nil {
		return &apiextensionsv1.JSONSchemaProps{}
	}
	if schema.Type == "array" && schema.Items != nil && schema.Items.Schema != nil {
		return schema.Items.Schema
	}
	return schema
}

func sortedKeys(m map[string]apiextensionsv1.JSONSchemaProps) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
