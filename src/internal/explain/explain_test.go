package explain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
)

const multiVersionTestCRD = `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.example.io
spec:
  group: example.io
  names:
    kind: Widget
    listKind: WidgetList
    plural: widgets
    shortNames:
    - wg
    singular: widget
  scope: Cluster
  versions:
  - name: v1alpha1
    served: true
    storage: false
    schema:
      openAPIV3Schema:
        description: Widget v1alpha1 root schema.
        type: object
        required:
        - spec
        properties:
          apiVersion:
            description: |-
              APIVersion defines the schema version.
              Second line of description.
            type: string
          kind:
            description: Kind is the resource type.
            type: string
          metadata:
            type: object
          spec:
            description: Legacy spec for v1alpha1.
            type: object
            properties:
              legacyField:
                description: Only exists in v1alpha1.
                type: string
  - name: v1alpha2
    served: true
    storage: true
    schema:
      openAPIV3Schema:
        description: Widget v1alpha2 root schema.
        type: object
        required:
        - spec
        properties:
          apiVersion:
            description: APIVersion defines the schema version.
            type: string
          kind:
            description: Kind is the resource type.
            type: string
          metadata:
            type: object
          spec:
            description: Spec defines the desired state of Widget.
            type: object
            required:
            - mode
            x-kubernetes-validations:
            - message: mode and target must be compatible
              rule: self.mode != 'advanced' || has(self.target)
            properties:
              mode:
                description: Mode selects widget behavior.
                type: string
                default: standard
                enum:
                - standard
                - advanced
              target:
                description: Target hostname for advanced mode.
                type: string
                format: hostname
                minLength: 1
                maxLength: 253
                pattern: '^[a-z0-9.-]+$'
              extras:
                description: Arbitrary extra settings.
                x-kubernetes-preserve-unknown-fields: true
              labels:
                description: Key-value labels.
                type: object
                additionalProperties:
                  type: string
              items:
                description: List of child items.
                type: array
                x-kubernetes-list-type: map
                x-kubernetes-list-map-keys:
                - name
                items:
                  type: object
                  required:
                  - name
                  properties:
                    name:
                      description: Item identifier.
                      type: string
                      minLength: 1
                    tags:
                      description: Item tags.
                      type: array
                      minItems: 1
                      maxItems: 10
                      items:
                        type: string
                    weight:
                      description: Relative scheduling weight.
                      type: number
                      default: 10
                      minimum: 0
                      maximum: 100.5
`

func mustTestRegistry(t *testing.T) *Registry {
	t.Helper()
	reg, err := NewRegistry([]byte(multiVersionTestCRD))
	require.NoError(t, err)
	return reg
}

func TestNewRegistryAndVersions(t *testing.T) {
	t.Parallel()

	reg := mustTestRegistry(t)
	res := reg.DefaultResource()
	require.NotNil(t, res)
	assert.Equal(t, "example.io", res.Group)
	assert.Equal(t, "Widget", res.Kind)
	assert.Equal(t, "v1alpha2", res.DefaultVersion().Name)
	assert.Equal(t, "example.io/v1alpha2", res.DefaultVersion().APIVersion)
	assert.Equal(t, []string{"example.io/v1alpha1", "example.io/v1alpha2"}, res.SupportedAPIVersions())

	for _, alias := range []string{"Widget", "widget", "widgets", "wg", "WG"} {
		found, ok := reg.LookupResource(alias)
		assert.True(t, ok, "expected lookup for %q", alias)
		assert.Same(t, res, found)
	}
	_, ok := reg.LookupResource("unknown")
	assert.False(t, ok)

	t.Run("version lookup accepts full and shorthand", func(t *testing.T) {
		v, err := res.Version("example.io/v1alpha1")
		require.NoError(t, err)
		assert.Equal(t, "v1alpha1", v.Name)

		v, err = res.Version("v1alpha1")
		require.NoError(t, err)
		assert.Equal(t, "v1alpha1", v.Name)

		v, err = res.Version("")
		require.NoError(t, err)
		assert.Equal(t, "v1alpha2", v.Name)

		_, err = res.Version("example.io/v999")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unsupported apiVersion")
		assert.Contains(t, err.Error(), "example.io/v1alpha1")
		assert.Contains(t, err.Error(), "example.io/v1alpha2")
	})
}

func TestNewRegistryErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		crds        [][]byte
		wantErrPart string
	}{
		{
			name:        "no CRDs provided",
			crds:        nil,
			wantErrPart: "at least one CRD",
		},
		{
			name:        "invalid YAML",
			crds:        [][]byte{[]byte("kind: [broken")},
			wantErrPart: "unmarshal CRD YAML",
		},
		{
			name:        "wrong kind",
			crds:        [][]byte{[]byte("apiVersion: v1\nkind: ConfigMap\n")},
			wantErrPart: "expected CustomResourceDefinition",
		},
		{
			name:        "missing versions",
			crds:        [][]byte{[]byte("apiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nspec:\n  names:\n    kind: Foo\n")},
			wantErrPart: "defines no versions",
		},
		{
			name:        "missing openAPIV3Schema",
			crds:        [][]byte{[]byte("apiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nspec:\n  names:\n    kind: Foo\n  versions:\n  - name: v1\n")},
			wantErrPart: "openAPIV3Schema",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := NewRegistry(tt.crds...)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErrPart)
		})
	}
}

func TestResolveVersionReadOnlyAutoDetect(t *testing.T) {
	t.Parallel()

	reg := mustTestRegistry(t)
	res := reg.DefaultResource()

	tests := []struct {
		name           string
		explicit       string
		configContent  string
		createFile     bool
		wantVersion    string
		wantNoticePart string
		wantErrPart    string
	}{
		{
			name:        "missing config file falls back to storage version",
			createFile:  false,
			wantVersion: "v1alpha2",
		},
		{
			name:          "empty config file falls back to storage version",
			createFile:    true,
			configContent: "\n",
			wantVersion:   "v1alpha2",
		},
		{
			name:       "auto-detects v1alpha1 from config file",
			createFile: true,
			configContent: `apiVersion: example.io/v1alpha1
kind: Widget
metadata:
  name: my-widget
spec:
  legacyField: hello
`,
			wantVersion: "v1alpha1",
		},
		{
			name:       "explicit flag overrides unsupported config file",
			explicit:   "v1alpha1",
			createFile: true,
			configContent: `apiVersion: example.io/v999
kind: Widget
`,
			wantVersion: "v1alpha1",
		},
		{
			name:       "unsupported apiVersion in config file returns error",
			createFile: true,
			configContent: `apiVersion: example.io/v999
kind: Widget
`,
			wantErrPart: "unsupported apiVersion",
		},
		{
			name:       "mismatched kind in config file returns error",
			createFile: true,
			configContent: `apiVersion: example.io/v1alpha2
kind: OtherKind
`,
			wantErrPart: "expected \"Widget\"",
		},
		{
			name:       "shorthand apiVersion in config file is rejected",
			createFile: true,
			configContent: `apiVersion: v1alpha2
kind: Widget
`,
			wantErrPart: "unsupported apiVersion",
		},
		{
			name:       "unsupported legacy version in config file returns error",
			createFile: true,
			configContent: `version: v1alpha99
clusters: []
`,
			wantErrPart: "unsupported legacy version",
		},
		{
			name:       "legacy versioned config emits notice and explains storage version",
			createFile: true,
			configContent: `version: v1alpha6
clusters: []
`,
			wantVersion:    "v1alpha2",
			wantNoticePart: "legacy config version",
		},
		{
			name:       "unversioned legacy config emits notice and explains storage version",
			createFile: true,
			configContent: `clusters:
  - name: hub
`,
			wantVersion:    "v1alpha2",
			wantNoticePart: "legacy config format",
		},
		{
			name:          "malformed yaml returns error",
			createFile:    true,
			configContent: "apiVersion: [broken",
			wantErrPart:   "parse config file",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tempDir := t.TempDir()
			cfgPath := filepath.Join(tempDir, "config.yaml")
			if tt.createFile {
				require.NoError(t, os.WriteFile(cfgPath, []byte(tt.configContent), 0o600))
			}

			got, err := res.ResolveVersion(tt.explicit, cfgPath)
			if tt.wantErrPart != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErrPart)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, tt.wantVersion, got.Version.Name)
			if tt.wantNoticePart != "" {
				assert.Contains(t, got.Notice, tt.wantNoticePart)
			} else {
				assert.Empty(t, got.Notice)
			}

			// Verify strictly read-only: file content must remain completely untouched.
			if tt.createFile {
				after, readErr := os.ReadFile(cfgPath)
				require.NoError(t, readErr)
				assert.Equal(t, tt.configContent, string(after))
			}
		})
	}
}

func TestResolvePath(t *testing.T) {
	t.Parallel()

	reg := mustTestRegistry(t)
	res := reg.DefaultResource()
	v2 := res.DefaultVersion()
	v1, err := res.Version("v1alpha1")
	require.NoError(t, err)

	tests := []struct {
		name        string
		version     *VersionSchema
		rawPath     string
		wantPath    []string
		wantType    string
		wantReq     bool
		wantErrPart string
	}{
		{
			name:     "empty path resolves root resource",
			version:  v2,
			rawPath:  "",
			wantPath: nil,
			wantType: "object",
		},
		{
			name:     "resource alias alone resolves root resource",
			version:  v2,
			rawPath:  "wg",
			wantPath: nil,
			wantType: "object",
		},
		{
			name:     "direct nested field path",
			version:  v2,
			rawPath:  "spec.mode",
			wantPath: []string{"spec", "mode"},
			wantType: "string",
			wantReq:  true,
		},
		{
			name:     "resource prefixed field path",
			version:  v2,
			rawPath:  "widget.spec.target",
			wantPath: []string{"spec", "target"},
			wantType: "string",
			wantReq:  false,
		},
		{
			name:     "transparently traverses array items",
			version:  v2,
			rawPath:  "spec.items.name",
			wantPath: []string{"spec", "items", "name"},
			wantType: "string",
			wantReq:  true,
		},
		{
			name:     "v1alpha1 field resolves on v1alpha1",
			version:  v1,
			rawPath:  "spec.legacyField",
			wantPath: []string{"spec", "legacyField"},
			wantType: "string",
		},
		{
			name:        "v1alpha1 field fails on v1alpha2 with available fields",
			version:     v2,
			rawPath:     "spec.legacyField",
			wantErrPart: "available fields: extras, items, labels, mode, target",
		},
		{
			name:        "empty segment rejected",
			version:     v2,
			rawPath:     "spec..mode",
			wantErrPart: "empty path segment",
		},
		{
			name:        "trailing dot rejected",
			version:     v2,
			rawPath:     "spec.",
			wantErrPart: "empty path segment",
		},
		{
			name:        "traversing into scalar field fails cleanly",
			version:     v2,
			rawPath:     "spec.mode.sub",
			wantErrPart: "has no child fields",
		},
		{
			name:        "traversing into schemaless field fails cleanly",
			version:     v2,
			rawPath:     "spec.extras.anything",
			wantErrPart: "schemaless",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			parsedRes, segments, parseErr := reg.ParsePath(tt.rawPath)
			if parseErr != nil {
				require.NotEmpty(t, tt.wantErrPart, "unexpected parse error: %v", parseErr)
				assert.Contains(t, parseErr.Error(), tt.wantErrPart)
				return
			}

			target, resolveErr := Resolve(parsedRes, tt.version, segments)
			if tt.wantErrPart != "" {
				require.Error(t, resolveErr)
				assert.Contains(t, resolveErr.Error(), tt.wantErrPart)
				return
			}

			require.NoError(t, resolveErr)
			assert.Equal(t, tt.wantPath, target.FieldPath)
			assert.Equal(t, tt.wantType, target.Schema.Type)
			assert.Equal(t, tt.wantReq, target.Required)
		})
	}
}

func TestFormatOutput(t *testing.T) {
	t.Parallel()

	reg := mustTestRegistry(t)
	res := reg.DefaultResource()
	v2 := res.DefaultVersion()
	v1, err := res.Version("v1alpha1")
	require.NoError(t, err)

	tests := []struct {
		name           string
		version        *VersionSchema
		path           []string
		wantParts      []string
		wantAbsent     []string
		wantOrderedSeq []string
	}{
		{
			name:    "root resource output",
			version: v2,
			path:    nil,
			wantParts: []string{
				"GROUP:      example.io",
				"KIND:       Widget",
				"VERSION:    v1alpha2",
				"RESOURCE: Widget <Object>",
				"Widget v1alpha2 root schema.",
				"FIELDS:",
				"spec\t<Object> -required-",
				"metadata\t<Object>",
				"<empty>",
			},
		},
		{
			name:    "object field with validations and child constraints",
			version: v2,
			path:    []string{"spec"},
			wantParts: []string{
				"FIELD: spec <Object> -required-",
				"VALIDATIONS:",
				"- mode and target must be compatible",
				"mode\t<string> -required-",
				"Default: standard",
				"Enum: standard, advanced",
				"labels\t<map[string]string>",
				"items\t<[]Object>",
				"extras\t<any>",
			},
			wantOrderedSeq: []string{
				"  extras\t",
				"  items\t",
				"  labels\t",
				"  mode\t",
				"  target\t",
			},
		},
		{
			name:    "leaf field constraints",
			version: v2,
			path:    []string{"spec", "target"},
			wantParts: []string{
				"FIELD: target <string>",
				"CONSTRAINTS:",
				"Format: hostname",
				"Pattern: ^[a-z0-9.-]+$",
				"MinLength: 1",
				"MaxLength: 253",
			},
			wantAbsent: []string{"FIELDS:"},
		},
		{
			name:    "numeric field minimum maximum and non-string default",
			version: v2,
			path:    []string{"spec", "items", "weight"},
			wantParts: []string{
				"FIELD: weight <number>",
				"CONSTRAINTS:",
				"Default: 10",
				"Minimum: 0",
				"Maximum: 100.5",
			},
			wantAbsent: []string{"FIELDS:"},
		},
		{
			name:    "array field minItems and maxItems constraints",
			version: v2,
			path:    []string{"spec", "items", "tags"},
			wantParts: []string{
				"FIELD: tags <[]string>",
				"CONSTRAINTS:",
				"MinItems: 1",
				"MaxItems: 10",
			},
			wantAbsent: []string{"FIELDS:"},
		},
		{
			name:    "map field with additionalProperties formats as map type",
			version: v2,
			path:    []string{"spec", "labels"},
			wantParts: []string{
				"FIELD: labels <map[string]string>",
				"Key-value labels.",
			},
			wantAbsent: []string{"FIELDS:"},
		},
		{
			name:    "array field with list-map-keys and item fields",
			version: v2,
			path:    []string{"spec", "items"},
			wantParts: []string{
				"FIELD: items <[]Object>",
				"ListType: map (keys: name)",
				"FIELDS:",
				"name\t<string> -required-",
				"tags\t<[]string>",
				"MinItems: 1 | MaxItems: 10",
				"weight\t<number>",
				"Default: 10 | Minimum: 0 | Maximum: 100.5",
			},
		},
		{
			name:    "schemaless field shows preserve-unknown-fields constraint",
			version: v2,
			path:    []string{"spec", "extras"},
			wantParts: []string{
				"FIELD: extras <any>",
				"PreserveUnknownFields: true (accepts arbitrary fields)",
			},
		},
		{
			name:    "multiline description preserves indentation",
			version: v1,
			path:    []string{"apiVersion"},
			wantParts: []string{
				"    APIVersion defines the schema version.\n    Second line of description.",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			target, resolveErr := Resolve(res, tt.version, tt.path)
			require.NoError(t, resolveErr)

			out := Format(target)
			for _, part := range tt.wantParts {
				assert.Contains(t, out, part)
			}
			for _, absent := range tt.wantAbsent {
				assert.NotContains(t, out, absent)
			}
			prevIdx := -1
			for _, token := range tt.wantOrderedSeq {
				idx := strings.Index(out, token)
				require.Greater(t, idx, prevIdx, "expected %q after previous field in output", token)
				prevIdx = idx
			}
		})
	}
}

func TestFormatHelpersEdgeCases(t *testing.T) {
	t.Parallel()

	typeTests := []struct {
		name   string
		schema *apiextensionsv1.JSONSchemaProps
		want   string
	}{
		{
			name:   "nil schema",
			schema: nil,
			want:   "any",
		},
		{
			name:   "array without items schema",
			schema: &apiextensionsv1.JSONSchemaProps{Type: "array"},
			want:   "[]any",
		},
		{
			name: "empty type with properties",
			schema: &apiextensionsv1.JSONSchemaProps{
				Properties: map[string]apiextensionsv1.JSONSchemaProps{"foo": {Type: "string"}},
			},
			want: "Object",
		},
		{
			name: "nested map of arrays",
			schema: &apiextensionsv1.JSONSchemaProps{
				Type: "object",
				AdditionalProperties: &apiextensionsv1.JSONSchemaPropsOrBool{
					Schema: &apiextensionsv1.JSONSchemaProps{
						Type:  "array",
						Items: &apiextensionsv1.JSONSchemaPropsOrArray{Schema: &apiextensionsv1.JSONSchemaProps{Type: "integer"}},
					},
				},
			},
			want: "map[string][]integer",
		},
	}

	for _, tt := range typeTests {
		t.Run("formatType/"+tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, formatType(tt.schema))
		})
	}

	t.Run("collectConstraints/listMapKeys without listType", func(t *testing.T) {
		t.Parallel()
		got := collectConstraints(&apiextensionsv1.JSONSchemaProps{
			Type:         "array",
			XListMapKeys: []string{"id", "region"},
		})
		assert.Equal(t, []string{"ListMapKeys: id, region"}, got)
	})

	t.Run("collectValidations/array item rule fallback when message is empty", func(t *testing.T) {
		t.Parallel()
		got := collectValidations(&apiextensionsv1.JSONSchemaProps{
			Type: "array",
			Items: &apiextensionsv1.JSONSchemaPropsOrArray{
				Schema: &apiextensionsv1.JSONSchemaProps{
					Type: "object",
					XValidations: apiextensionsv1.ValidationRules{
						{Rule: "size(self.name) > 0"},
					},
				},
			},
		})
		assert.Equal(t, []string{"size(self.name) > 0"}, got)
	})
}
