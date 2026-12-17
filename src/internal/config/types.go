package config

import (
	"encoding/json"
	"iter"
	"slices"

	"github.com/kubara-io/kubara/internal/config/migrations"
	"github.com/kubara-io/kubara/internal/service"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	ConfigVersionV1Alpha1 = "v1alpha1"
	ConfigVersionV1Alpha2 = "v1alpha2"
	ConfigVersionV1Alpha3 = "v1alpha3"
	ConfigVersionV1Alpha4 = "v1alpha4"
	ConfigVersionV1Alpha5 = "v1alpha5"
	ConfigVersionV1Alpha6 = "v1alpha6"
	ConfigVersionV1Alpha7 = "v1alpha7"
)

const (
	Hub   string = "hub"
	Spoke string = "spoke"
)

// TerraformProvider identifies an infrastructure provider supported by catalog generation.
type TerraformProvider string

const (
	TerraformProviderNone         TerraformProvider = "none"
	TerraformProviderStackit      TerraformProvider = "stackit"
	TerraformProviderTCloudPublic TerraformProvider = "t-cloud-public"
)

var supportedTerraformProviders = [...]TerraformProvider{
	TerraformProviderStackit,
	TerraformProviderTCloudPublic,
}

// IsSupported reports whether kubara supports Terraform generation for the provider.
func (p TerraformProvider) IsSupported() bool {
	return slices.Contains(supportedTerraformProviders[:], p)
}

// SupportedTerraformProviders returns the providers supported by Terraform generation.
func SupportedTerraformProviders() []TerraformProvider {
	return append([]TerraformProvider(nil), supportedTerraformProviders[:]...)
}

// PlatformSetup is the Schema for the platformsetups API.
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster,shortName=ps
type PlatformSetup struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// Spec defines the desired state of the platform setup configuration.
	Spec Config `json:"spec"`
}

// Config is the root of the configuration structure.
// +kubebuilder:validation:XValidation:rule="!has(self.spokes) || self.spokes.all(s, s.name != self.hub.name)",message="spoke cluster names must not duplicate the hub cluster name"
type Config struct {
	// BootstrapCatalog is the global bootstrap catalog reference.
	// +kubebuilder:validation:MinLength=1
	// +optional
	BootstrapCatalog *string `json:"bootstrapCatalog,omitempty"`

	// Config configures platform-wide settings.
	// +optional
	Config *PlatformConfig `json:"config,omitempty"`

	// GitOps defines the GitOps engine and repository tracking configuration.
	GitOps *GitOps `json:"gitops"`

	// Hub defines the configuration for the single hub cluster.
	Hub Cluster `json:"hub"`

	// Spokes defines the list of spoke Kubernetes clusters managed from the hub.
	// +listType=map
	// +listMapKey=name
	// +optional
	Spokes []SpokeCluster `json:"spokes,omitempty"`
}

// PlatformConfig configures platform-wide settings.
type PlatformConfig struct {
	// DefaultImagePullSecrets configures platform-wide default image pull secrets inherited by clusters.
	// +optional
	DefaultImagePullSecrets *DefaultImagePullSecrets `json:"defaultImagePullSecrets,omitempty"`
}

// ImagePullSecretReference identifies a Kubernetes image pull Secret by name.
type ImagePullSecretReference struct {
	// Name is the Kubernetes Secret name (DNS-1123 subdomain, max 253 chars).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`
	Name string `json:"name"`
}

// DefaultImagePullSecrets configures platform-wide default image pull secrets.
// +kubebuilder:validation:XValidation:rule="!(has(self.enabled) && self.enabled) || (has(self.secrets) && size(self.secrets) > 0)",message="secrets must contain at least one entry when enabled is true"
// +kubebuilder:validation:XValidation:rule="(has(self.enabled) && self.enabled) || !has(self.secrets)",message="secrets must not be set when enabled is false"
type DefaultImagePullSecrets struct {
	// Enabled controls whether platform-wide default image pull secrets are active.
	// +kubebuilder:default=false
	// +optional
	Enabled bool `json:"enabled"`

	// Secrets is the list of default Kubernetes image pull Secret references used when enabled is true.
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=1
	// +optional
	Secrets []ImagePullSecretReference `json:"secrets,omitempty"`
}

// DefaultImagePullSecretName is the default Kubernetes Secret name scaffolded for
// new and migrated platform configurations.
const DefaultImagePullSecretName = migrations.DefaultImagePullSecretName

// ImagePullSecretsMode selects how a cluster resolves its effective image pull secrets.
type ImagePullSecretsMode string

const (
	ImagePullSecretsModeInherit  ImagePullSecretsMode = "inherit"
	ImagePullSecretsModeDisabled ImagePullSecretsMode = "disabled"
	ImagePullSecretsModeOverride ImagePullSecretsMode = "override"
)

// ClusterImagePullSecrets configures per-cluster image pull secret resolution.
// +kubebuilder:validation:XValidation:rule="(!has(self.mode) || self.mode != 'override') || (has(self.secrets) && size(self.secrets) > 0)",message="secrets must contain at least one entry when mode is override"
// +kubebuilder:validation:XValidation:rule="(has(self.mode) && self.mode == 'override') || !has(self.secrets)",message="secrets must only be set when mode is override"
type ClusterImagePullSecrets struct {
	// Mode selects whether the cluster inherits platform defaults, disables pull secrets, or overrides them.
	// +kubebuilder:default=inherit
	// +kubebuilder:validation:Enum=inherit;disabled;override
	// +optional
	Mode ImagePullSecretsMode `json:"mode,omitempty"`

	// Secrets is the list of Kubernetes image pull Secret references used when mode is override.
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=1
	// +optional
	Secrets []ImagePullSecretReference `json:"secrets,omitempty"`
}

// DefaultImagePullSecrets returns the platform-wide default image pull secrets configuration, or nil if unset.
func (c *Config) DefaultImagePullSecrets() *DefaultImagePullSecrets {
	if c == nil || c.Config == nil {
		return nil
	}
	return c.Config.DefaultImagePullSecrets
}

// AllClusters yields pointers to the hub cluster followed by all spoke clusters.
func (c *Config) AllClusters() iter.Seq[*Cluster] {
	return func(yield func(*Cluster) bool) {
		if c == nil {
			return
		}
		if !yield(&c.Hub) {
			return
		}
		for i := range c.Spokes {
			if !yield(&c.Spokes[i].Cluster) {
				return
			}
		}
	}
}

// FindCluster returns a pointer to the cluster with the given name, or nil if not found.
func (c *Config) FindCluster(name string) *Cluster {
	if c == nil {
		return nil
	}
	if c.Hub.Name == name {
		return &c.Hub
	}
	for i := range c.Spokes {
		if c.Spokes[i].Name == name {
			return &c.Spokes[i].Cluster
		}
	}
	return nil
}

// GitOpsEngine identifies the GitOps controller engine.
type GitOpsEngine string

const (
	GitOpsEngineArgoCD GitOpsEngine = "argocd"
)

type GitOpsSelfManagedStatus string

const (
	GitOpsSelfManagedEnabled  GitOpsSelfManagedStatus = "enabled"
	GitOpsSelfManagedDisabled GitOpsSelfManagedStatus = "disabled"
)

// GitOps defines top-level GitOps configuration.
type GitOps struct {
	// Engine specifies the GitOps engine implementation.
	// +kubebuilder:default=argocd
	// +kubebuilder:validation:Enum=argocd
	// +optional
	Engine GitOpsEngine `json:"engine,omitempty"`

	// SelfManaged indicates whether the GitOps engine should be self-managed by the platform.
	// +kubebuilder:default=enabled
	// +kubebuilder:validation:Enum=enabled;disabled
	// +optional
	SelfManaged GitOpsSelfManagedStatus `json:"selfManaged,omitempty"`

	// Repo configures the Git or OCI repository sources.
	Repo RepoProto `json:"repo"`

	// HelmRepo configures an optional Helm chart repository.
	// +optional
	HelmRepo *HelmRepository `json:"helmRepo,omitempty"`

	// ClusterSecrets configures spoke cluster credential provisioning into the GitOps engine.
	// +optional
	ClusterSecrets ClusterSecrets `json:"clusterSecrets,omitempty"`
}

// ClusterConfig configures cluster-level settings.
type ClusterConfig struct {
	// ImagePullSecrets configures image pull secret resolution for this cluster.
	// +optional
	ImagePullSecrets *ClusterImagePullSecrets `json:"imagePullSecrets,omitempty"`
}

// Cluster defines the configuration for a single Kubernetes cluster.
type Cluster struct {
	// Name is the unique identifier for the cluster.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Type specifies whether this cluster is a hub or spoke cluster.
	// Omitted from persisted config (derived from its location under spec.hub vs spec.spokes),
	// and used at runtime for bootstrap dispatch, catalog service filtering, CLI output, and
	// template rendering (emitted via MarshalJSON).
	Type string `json:"-"`

	// Stage is the deployment environment stage (e.g., dev, staging, prod).
	// +kubebuilder:default=dev
	// +kubebuilder:validation:MinLength=1
	// +optional
	Stage string `json:"stage,omitempty"`

	// Deprecated: use Networking.Ingress.ClassName. Retained for older catalogs.
	IngressClassName string `json:"-"`

	// Networking configures routing settings consumed by catalog templates.
	// +optional
	Networking ClusterNetworking `json:"networking,omitempty"`

	// DNSName is the primary domain name for the cluster.
	// +kubebuilder:validation:Format=hostname
	DNSName string `json:"dnsName"`

	// SSOOrg is the single sign-on organization identifier for access control.
	// +kubebuilder:validation:MinLength=1
	// +optional
	SSOOrg string `json:"ssoOrg,omitempty"`

	// SSOTeam is the single sign-on team identifier within the organization.
	// +kubebuilder:validation:MinLength=1
	// +optional
	SSOTeam string `json:"ssoTeam,omitempty"`

	// Terraform configures infrastructure provisioning for the cluster.
	// +optional
	Terraform *Terraform `json:"terraform,omitempty"`

	// Config configures cluster-level settings for this cluster.
	// +optional
	Config *ClusterConfig `json:"config,omitempty"`

	// Catalogs specifies additional catalog references available to this cluster.
	// +optional
	Catalogs []string `json:"catalogs,omitempty"`

	// Services configures the platform services deployed on this cluster.
	// +kubebuilder:validation:Schemaless
	// +kubebuilder:pruning:PreserveUnknownFields
	Services service.Services `json:"services"`
}

func (c Cluster) MarshalJSON() ([]byte, error) {
	type Alias Cluster
	return json.Marshal(&struct {
		Alias
		Type             string `json:"type,omitempty"`
		IngressClassName string `json:"ingressClassName,omitempty"`
	}{
		Alias:            Alias(c),
		Type:             c.Type,
		IngressClassName: c.IngressClassName,
	})
}

// SpokeCluster defines the configuration for a spoke Kubernetes cluster managed from the hub.
type SpokeCluster struct {
	Cluster `json:",inline"`

	// GitOpsOverrides allows overriding selected top-level GitOps settings for this spoke cluster.
	// +optional
	GitOpsOverrides *GitOpsOverrides `json:"gitopsOverrides,omitempty"`
}

func (s SpokeCluster) MarshalJSON() ([]byte, error) {
	type Alias Cluster
	return json.Marshal(&struct {
		Alias
		Type             string           `json:"type,omitempty"`
		IngressClassName string           `json:"ingressClassName,omitempty"`
		GitOpsOverrides  *GitOpsOverrides `json:"gitopsOverrides,omitempty"`
	}{
		Alias:            Alias(s.Cluster),
		Type:             s.Type,
		IngressClassName: s.IngressClassName,
		GitOpsOverrides:  s.GitOpsOverrides,
	})
}

// GitOpsOverrides allows a spoke cluster to override selected top-level GitOps settings.
type GitOpsOverrides struct {
	// TargetRevision overrides the Git branch, tag, or commit tracked for this spoke cluster.
	// +kubebuilder:validation:MinLength=1
	// +optional
	TargetRevision string `json:"targetRevision,omitempty"`

	// Path overrides the repository subdirectory path for this spoke cluster.
	// +optional
	Path string `json:"path,omitempty"`
}

// ClusterNetworking contains the shared routing inputs for catalog templates.
// +kubebuilder:validation:XValidation:rule="!has(self.type) || self.type != 'gateway' || has(self.gateway)",message="networking.gateway is required when type is gateway"
type ClusterNetworking struct {
	// Type selects the routing API (Ingress or Gateway API) used by catalog templates.
	// +kubebuilder:validation:Enum=ingress;gateway
	// +kubebuilder:default=ingress
	// +optional
	Type NetworkingType `json:"type,omitempty"`

	// Ingress configures global Ingress settings.
	// +optional
	Ingress *IngressNetworking `json:"ingress,omitempty"`

	// Gateway configures global Gateway settings.
	// +optional
	Gateway *service.GatewayReference `json:"gateway,omitempty"`
}

// NetworkingType selects the routing API.
type NetworkingType string

const (
	NetworkingIngress NetworkingType = "ingress"
	NetworkingGateway NetworkingType = "gateway"
)

// IngressNetworking contains Ingress-specific routing settings.
type IngressNetworking struct {
	// ClassName is the Ingress class name to use for routing resources.
	// +kubebuilder:default=traefik
	// +kubebuilder:validation:MinLength=1
	// +optional
	ClassName string `json:"className,omitempty"`
}

// Terraform configures infrastructure provisioning for a cluster.
// +kubebuilder:validation:XValidation:rule="self.provider == 'none' || (has(self.projectId) && has(self.kubernetesVersion) && has(self.dns))",message="projectId, kubernetesVersion, and dns are required when terraform.provider is enabled"
// +kubebuilder:validation:XValidation:rule="self.provider != 'stackit' || self.kubernetesType in ['ske', 'edge']",message="stackit supports kubernetesType ske or edge"
// +kubebuilder:validation:XValidation:rule="self.provider != 't-cloud-public' || self.kubernetesType == 'cce'",message="t-cloud-public supports kubernetesType cce"
type Terraform struct {
	// Provider specifies the infrastructure provider to use for cluster provisioning.
	// +kubebuilder:default=none
	// +kubebuilder:validation:Enum=none;stackit;t-cloud-public
	Provider TerraformProvider `json:"provider"`

	// ProjectID is the cloud provider project or tenant identifier.
	// +kubebuilder:validation:MinLength=1
	// +optional
	ProjectID string `json:"projectId,omitempty"`

	// KubernetesType specifies the managed Kubernetes offering (e.g., ske, edge, cce).
	// +kubebuilder:default=ske
	// +kubebuilder:validation:Enum=edge;ske;cce
	// +optional
	KubernetesType string `json:"kubernetesType,omitempty"`

	// KubernetesVersion specifies the target Kubernetes version (e.g., 1.30 or 1.30.1).
	// +kubebuilder:validation:Pattern=`^[0-9]\.[0-9]+(\.[0-9]+)?$`
	// +optional
	KubernetesVersion string `json:"kubernetesVersion,omitempty"`

	// DNS configures the DNS settings for the infrastructure provider.
	// +optional
	DNS DNS `json:"dns,omitempty"`
}

// DNS defines domain name and contact information for DNS management.
type DNS struct {
	// Name is the managed DNS zone or domain name.
	// +kubebuilder:validation:Format=hostname
	Name string `json:"name"`

	// Email is the administrator contact email for DNS records.
	// +kubebuilder:validation:Format=email
	Email string `json:"email"`
}

type GitAuthMode string

const (
	GitAuthModeHTTPS     GitAuthMode = "https"
	GitAuthModeSSH       GitAuthMode = "ssh"
	GitAuthModeGitHubApp GitAuthMode = "github-app"
)

type ClusterSecretsProvider string

const (
	ClusterSecretsProviderAutoRotator     ClusterSecretsProvider = "auto-rotator"
	ClusterSecretsProviderExternalSecrets ClusterSecretsProvider = "external-secrets"
)

// ClusterSecrets contains settings for spoke cluster credential provisioning.
type ClusterSecrets struct {
	// The provider used for provisioning spoke cluster credentials into Argo CD.
	// +kubebuilder:default=auto-rotator
	// +kubebuilder:validation:Enum=auto-rotator;external-secrets
	// +required
	Provider ClusterSecretsProvider `json:"provider,omitempty"`
}

// RepoProto configures repository protocol sources and authentication for Argo CD.
// +kubebuilder:validation:XValidation:rule="has(self.git) != has(self.oci)",message="exactly one of git or oci must be configured"
type RepoProto struct {
	// AuthMode specifies the authentication mechanism used for Git operations.
	// +kubebuilder:validation:Enum=https;ssh;github-app
	// +optional
	AuthMode GitAuthMode `json:"authMode,omitempty"`

	// Git configures Git repositories for platform configs and components.
	// +optional
	Git *RepoType `json:"git,omitempty"`

	// OCI configures OCI registry repositories for platform configs and components.
	// +optional
	OCI *RepoType `json:"oci,omitempty"`
}

// RepoType specifies the repository targets for platform configurations and components.
type RepoType struct {
	// Configs is the repository containing platform configuration definitions.
	Configs Repository `json:"configs"`

	// Components is the repository containing platform component manifests.
	Components Repository `json:"components"`
}

// Repository defines a source repository location, target path, and revision.
type Repository struct {
	// URL is the repository address (e.g. HTTPS or SSH URL).
	// +kubebuilder:validation:MinLength=1
	URL string `json:"url"`

	// Path is an optional subdirectory path within the repository.
	// +optional
	Path string `json:"path,omitempty"`

	// TargetRevision is the branch, tag, or commit to track.
	// +kubebuilder:default=main
	// +kubebuilder:validation:MinLength=1
	// +optional
	TargetRevision string `json:"targetRevision,omitempty"`
}

// HelmRepository defines configuration for an external Helm chart repository.
type HelmRepository struct {
	// URL is the Helm chart repository URL.
	// +kubebuilder:validation:Format=uri
	URL string `json:"url"`
}
