package catalog

// TODO: renovate automatically upgrade / open PRs for releases of our catalogs
const (
	DefaultBootstrapCatalog = "oci://ghcr.io/kubara-io/catalogs/bootstrap:2026.50.2"
	DefaultGeneralCatalog   = "oci://ghcr.io/kubara-io/catalogs/general:2026.50.2"
)

const (
	BootstrapServiceArgoCD                   = "argo-cd"
	BootstrapServiceCRDs                     = "bootstrap-crds"
	BootstrapServiceClusterCredentialRotator = "cluster-credential-rotator"
	BootstrapServiceGatewayAPICRDs           = "gateway-api-crds"
)

var bootstrapServices = map[string]struct{}{
	BootstrapServiceArgoCD:                   {},
	BootstrapServiceCRDs:                     {},
	BootstrapServiceClusterCredentialRotator: {},
	BootstrapServiceGatewayAPICRDs:           {},
}

// IsBootstrapService reports whether the service is part of the implicit bootstrap foundation.
func IsBootstrapService(name string) bool {
	_, ok := bootstrapServices[name]
	return ok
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
