package explain

import (
	"fmt"
	"strings"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"sigs.k8s.io/yaml"
)

// VersionSchema represents one OpenAPI v3 schema version defined by a CRD.
type VersionSchema struct {
	Name       string
	APIVersion string
	Storage    bool
	Served     bool
	Schema     *apiextensionsv1.JSONSchemaProps
}

// Resource holds parsed metadata and versioned schemas for one CRD.
type Resource struct {
	Group      string
	Kind       string
	Singular   string
	Plural     string
	ShortNames []string
	Versions   []VersionSchema

	defaultVersion *VersionSchema
}

// Registry indexes one or more embedded CRDs by kind, singular, plural, and short names.
type Registry struct {
	defaultResource *Resource
	byName          map[string]*Resource
}

// NewRegistry parses raw CRD YAML documents into an explain Registry.
func NewRegistry(crdYAMLs ...[]byte) (*Registry, error) {
	if len(crdYAMLs) == 0 {
		return nil, fmt.Errorf("at least one CRD document is required")
	}

	reg := &Registry{
		byName: make(map[string]*Resource),
	}

	for i, raw := range crdYAMLs {
		res, err := parseCRD(raw)
		if err != nil {
			return nil, fmt.Errorf("parse CRD[%d]: %w", i, err)
		}
		if reg.defaultResource == nil {
			reg.defaultResource = res
		}
		for _, alias := range res.aliases() {
			reg.byName[alias] = res
		}
	}

	return reg, nil
}

func parseCRD(raw []byte) (*Resource, error) {
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.Unmarshal(raw, &crd); err != nil {
		return nil, fmt.Errorf("unmarshal CRD YAML: %w", err)
	}
	if crd.Kind != "CustomResourceDefinition" {
		return nil, fmt.Errorf("expected CustomResourceDefinition, got %q", crd.Kind)
	}
	if strings.TrimSpace(crd.Spec.Names.Kind) == "" {
		return nil, fmt.Errorf("CRD spec.names.kind is empty")
	}
	if len(crd.Spec.Versions) == 0 {
		return nil, fmt.Errorf("CRD %q defines no versions", crd.Spec.Names.Kind)
	}

	res := &Resource{
		Group:      crd.Spec.Group,
		Kind:       crd.Spec.Names.Kind,
		Singular:   crd.Spec.Names.Singular,
		Plural:     crd.Spec.Names.Plural,
		ShortNames: append([]string(nil), crd.Spec.Names.ShortNames...),
		Versions:   make([]VersionSchema, 0, len(crd.Spec.Versions)),
	}

	for _, v := range crd.Spec.Versions {
		if v.Schema == nil || v.Schema.OpenAPIV3Schema == nil {
			continue
		}
		apiVersion := v.Name
		if res.Group != "" {
			apiVersion = res.Group + "/" + v.Name
		}
		res.Versions = append(res.Versions, VersionSchema{
			Name:       v.Name,
			APIVersion: apiVersion,
			Storage:    v.Storage,
			Served:     v.Served,
			Schema:     v.Schema.OpenAPIV3Schema,
		})
	}

	if len(res.Versions) == 0 {
		return nil, fmt.Errorf("CRD %q defines no versions with an openAPIV3Schema", res.Kind)
	}

	res.defaultVersion = selectDefaultVersion(res.Versions)
	return res, nil
}

func selectDefaultVersion(versions []VersionSchema) *VersionSchema {
	for i := range versions {
		if versions[i].Storage {
			return &versions[i]
		}
	}
	for i := range versions {
		if versions[i].Served {
			return &versions[i]
		}
	}
	return &versions[0]
}

func (res *Resource) aliases() []string {
	candidates := make([]string, 0, 3+len(res.ShortNames))
	candidates = append(candidates, res.Kind, res.Singular, res.Plural)
	candidates = append(candidates, res.ShortNames...)

	aliases := make([]string, 0, len(candidates))
	for _, c := range candidates {
		c = strings.ToLower(strings.TrimSpace(c))
		if c != "" {
			aliases = append(aliases, c)
		}
	}
	return aliases
}

// DefaultResource returns the primary registered resource.
func (r *Registry) DefaultResource() *Resource {
	return r.defaultResource
}

// LookupResource resolves a resource by kind, singular, plural, or short name (case-insensitive).
func (r *Registry) LookupResource(name string) (*Resource, bool) {
	res, ok := r.byName[strings.ToLower(strings.TrimSpace(name))]
	return res, ok
}

// DefaultVersion returns the storage (or first served) schema version of the resource.
func (res *Resource) DefaultVersion() *VersionSchema {
	return res.defaultVersion
}

// SupportedAPIVersions returns all supported group/version strings in CRD order.
func (res *Resource) SupportedAPIVersions() []string {
	out := make([]string, len(res.Versions))
	for i, v := range res.Versions {
		out[i] = v.APIVersion
	}
	return out
}

// Version looks up a schema version by full apiVersion (e.g. "kubara.io/v1alpha7")
// or shorthand version name (e.g. "v1alpha7"). An empty string returns the default version.
func (res *Resource) Version(apiVersion string) (*VersionSchema, error) {
	query := strings.TrimSpace(apiVersion)
	if query == "" {
		return res.defaultVersion, nil
	}

	for i := range res.Versions {
		if res.Versions[i].APIVersion == query || res.Versions[i].Name == query {
			return &res.Versions[i], nil
		}
	}

	return nil, res.unsupportedAPIVersionError(query)
}

// VersionExact looks up a schema version requiring an exact full apiVersion match
// (e.g. "kubara.io/v1alpha7"), as written in a Kubernetes manifest.
func (res *Resource) VersionExact(apiVersion string) (*VersionSchema, error) {
	query := strings.TrimSpace(apiVersion)
	for i := range res.Versions {
		if res.Versions[i].APIVersion == query {
			return &res.Versions[i], nil
		}
	}

	return nil, res.unsupportedAPIVersionError(query)
}

func (res *Resource) unsupportedAPIVersionError(query string) error {
	return fmt.Errorf(
		"unsupported apiVersion %q for %s (supported versions: %s)",
		query,
		res.Kind,
		strings.Join(res.SupportedAPIVersions(), ", "),
	)
}
