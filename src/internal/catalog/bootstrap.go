package catalog

import "fmt"

// TODO: renovate automatically upgrade / open PRs for releases of our catalogs
const (
	DefaultBootstrapCatalog = "oci://ghcr.io/kubara-io/catalogs/bootstrap:2026.50.2"
	DefaultGeneralCatalog   = "oci://ghcr.io/kubara-io/catalogs/general:2026.50.2"
)

const (
	BootstrapServiceArgoCD                   = "argo-cd"
	BootstrapServiceFlux                     = "flux"
	BootstrapServiceCRDs                     = "bootstrap-crds"
	BootstrapServiceClusterCredentialRotator = "cluster-credential-rotator"
)

var bootstrapServices = map[string]struct{}{
	BootstrapServiceArgoCD:                   {},
	BootstrapServiceFlux:                     {},
	BootstrapServiceCRDs:                     {},
	BootstrapServiceClusterCredentialRotator: {},
}

var gitOpsEngineBootstrapServices = map[string]struct{}{
	BootstrapServiceArgoCD: {},
	BootstrapServiceFlux:   {},
}

// IsBootstrapService reports whether the service is part of the implicit bootstrap foundation.
func IsBootstrapService(name string) bool {
	_, ok := bootstrapServices[name]
	return ok
}

// IsGitOpsEngineBootstrapService reports whether the service is a GitOps engine bootstrap service.
func IsGitOpsEngineBootstrapService(name string) bool {
	_, ok := gitOpsEngineBootstrapServices[name]
	return ok
}

// BootstrapServiceForEngine returns the bootstrap service name for the given GitOps engine.
func BootstrapServiceForEngine(engine string) (string, error) {
	switch engine {
	case "", "argocd":
		return BootstrapServiceArgoCD, nil
	case "flux":
		return BootstrapServiceFlux, nil
	default:
		return "", fmt.Errorf("unsupported GitOps engine %q", engine)
	}
}

// UserConfigurableServices returns a catalog view without bootstrap-only services.
func (c Catalog) UserConfigurableServices() Catalog {
	filtered := Catalog{Services: make(map[string]ServiceDefinition, len(c.Services))}
	for name, definition := range c.Services {
		if IsBootstrapService(name) {
			continue
		}
		filtered.Services[name] = definition
	}
	return filtered
}
