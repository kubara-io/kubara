package config

// Deprecated: use GitOpsSelfManagedStatus instead.
type ArgoCDSelfManagedStatus = GitOpsSelfManagedStatus

const (
	ArgoCDSelfManagedEnabled  = GitOpsSelfManagedEnabled
	ArgoCDSelfManagedDisabled = GitOpsSelfManagedDisabled
)

// ArgoCD defines legacy configuration for Argo CD cluster integration and repository tracking.
// Retained for catalog template backwards compatibility when rendering cluster.argocd.
type ArgoCD struct {
	// SelfManaged indicates whether Argo CD should own its own Application and can
	// update itself based on a Git state.
	SelfManaged ArgoCDSelfManagedStatus `json:"selfManaged,omitempty"`

	// Repo configures the Git or OCI repository sources for Argo CD applications.
	Repo RepoProto `json:"repo"`

	// HelmRepo configures an optional Helm chart repository for Argo CD.
	HelmRepo *HelmRepository `json:"helmRepo,omitempty"`

	// ClusterSecrets configures spoke cluster credential provisioning into Argo CD.
	ClusterSecrets ClusterSecrets `json:"clusterSecrets,omitempty"`
}

// populateDeprecatedFields populates in-memory deprecated fields retained for
// backwards compatibility with older catalog templates.
func populateDeprecatedFields(cfg *Config) {
	for cluster := range cfg.AllClusters() {
		if cluster.Networking.Ingress != nil && cluster.Networking.Ingress.ClassName != "" {
			cluster.IngressClassName = cluster.Networking.Ingress.ClassName
		}
	}
}
