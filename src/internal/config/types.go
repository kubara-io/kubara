package config

import (
	"encoding/json"
	"slices"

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
// +kubebuilder:validation:XValidation:rule="self.clusters.size() == 0 || self.clusters.filter(c, c.type == 'hub').size() == 1",message="exactly one cluster must be of type hub"
type Config struct {
	// BootstrapCatalog is the global bootstrap catalog reference.
	// +kubebuilder:validation:MinLength=1
	// +optional
	BootstrapCatalog *string `json:"bootstrapCatalog,omitempty" yaml:"bootstrapCatalog,omitempty"`

	// DefaultImagePullSecrets configures the platform-wide default image pull secrets.
	// +optional
	DefaultImagePullSecrets *DefaultImagePullSecrets `json:"defaultImagePullSecrets,omitempty" yaml:"defaultImagePullSecrets,omitempty"`

	// Clusters defines the list of Kubernetes clusters managed by the platform.
	// +listType=map
	// +listMapKey=name
	Clusters []Cluster `json:"clusters" yaml:"clusters"`
}

// Cluster defines the configuration for a single Kubernetes cluster.
// +kubebuilder:validation:XValidation:rule="(has(self.type) && self.type == 'spoke') || has(self.argocd)",message="argocd is required when type is hub"
type Cluster struct {
	// Name is the unique identifier for the cluster.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Type specifies whether this cluster is a hub or spoke cluster.
	// +kubebuilder:default=hub
	// +kubebuilder:validation:Enum=hub;spoke
	// +optional
	Type string `json:"type,omitempty"`

	// Stage is the deployment environment stage (e.g., dev, staging, prod).
	// +kubebuilder:default=dev
	// +kubebuilder:validation:MinLength=1
	// +optional
	Stage string `json:"stage,omitempty"`

	// Deprecated: use Networking.Ingress.ClassName. Retained for older catalogs.
	IngressClassName string `json:"-" yaml:"-"`

	// Networking configures routing settings consumed by catalog templates.
	// +optional
	Networking ClusterNetworking `json:"networking,omitempty"`

	// ImagePullSecrets configures image pull secret resolution for this cluster.
	// +optional
	ImagePullSecrets *ClusterImagePullSecrets `json:"imagePullSecrets,omitempty"`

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

	// ArgoCD configures the Argo CD deployment and repository settings for the cluster.
	// +optional
	ArgoCD *ArgoCD `json:"argocd,omitempty"`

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
		IngressClassName string `json:"ingressClassName,omitempty"`
	}{
		Alias:            Alias(c),
		IngressClassName: c.IngressClassName,
	})
}

// ImagePullSecretReference identifies a Kubernetes image pull secret by name,
// matching pod.spec.imagePullSecrets (LocalObjectReference).
type ImagePullSecretReference struct {
	// Name is the Kubernetes Secret name (DNS-1123 subdomain).
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name"`
}

// DefaultImagePullSecrets configures platform-wide default image pull secrets.
// +kubebuilder:validation:XValidation:rule="!self.enabled || (has(self.secrets) && self.secrets.size() > 0)",message="defaultImagePullSecrets.secrets must contain at least one secret when enabled is true"
// +kubebuilder:validation:XValidation:rule="self.enabled || !has(self.secrets)",message="defaultImagePullSecrets.secrets must be omitted when enabled is false"
type DefaultImagePullSecrets struct {
	// Enabled controls whether platform-wide default image pull secrets are active.
	// +kubebuilder:default=false
	// +optional
	Enabled bool `json:"enabled"`

	// Secrets lists the default Kubernetes image pull secrets inherited by clusters.
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MinItems=1
	// +optional
	Secrets []ImagePullSecretReference `json:"secrets,omitempty"`
}

// ImagePullSecretsMode selects how a cluster resolves its image pull secrets.
type ImagePullSecretsMode string

const (
	ImagePullSecretsModeInherit  ImagePullSecretsMode = "inherit"
	ImagePullSecretsModeDisable  ImagePullSecretsMode = "disable"
	ImagePullSecretsModeOverride ImagePullSecretsMode = "override"
)

// ClusterImagePullSecrets configures per-cluster image pull secret resolution.
// +kubebuilder:validation:XValidation:rule="self.mode != 'override' || (has(self.secrets) && self.secrets.size() > 0)",message="imagePullSecrets.secrets must contain at least one secret when mode is override"
// +kubebuilder:validation:XValidation:rule="self.mode == 'override' || !has(self.secrets)",message="imagePullSecrets.secrets must only be set when mode is override"
type ClusterImagePullSecrets struct {
	// Mode controls whether this cluster inherits platform defaults, disables pull secrets, or overrides them.
	// +kubebuilder:default=inherit
	// +kubebuilder:validation:Enum=inherit;disable;override
	// +optional
	Mode ImagePullSecretsMode `json:"mode"`

	// Secrets lists the cluster-specific Kubernetes image pull secrets when mode is override.
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MinItems=1
	// +optional
	Secrets []ImagePullSecretReference `json:"secrets,omitempty"`
}

// ImagePullSecretsSource describes where a cluster's resolved image pull secrets came from.
type ImagePullSecretsSource string

const (
	ImagePullSecretsSourceDefault         ImagePullSecretsSource = "default"
	ImagePullSecretsSourceDefaultDisabled ImagePullSecretsSource = "default-disabled"
	ImagePullSecretsSourceClusterDisabled ImagePullSecretsSource = "cluster-disabled"
	ImagePullSecretsSourceClusterOverride ImagePullSecretsSource = "cluster-override"
)

// ResolvedImagePullSecrets holds the effective image pull secrets for a cluster and their provenance.
type ResolvedImagePullSecrets struct {
	Secrets []ImagePullSecretReference
	Source  ImagePullSecretsSource
}

// Names returns the resolved Kubernetes secret names in order.
func (r ResolvedImagePullSecrets) Names() []string {
	names := make([]string, len(r.Secrets))
	for i, secret := range r.Secrets {
		names[i] = secret.Name
	}
	return names
}

// SingleSecretName returns the secret name when exactly one image pull secret is resolved.
func (r ResolvedImagePullSecrets) SingleSecretName() (string, bool) {
	if len(r.Secrets) != 1 {
		return "", false
	}
	return r.Secrets[0].Name, true
}

// TemplateValue returns the resolved list formatted for template contexts (always a non-nil slice).
func (r ResolvedImagePullSecrets) TemplateValue() []map[string]any {
	out := make([]map[string]any, len(r.Secrets))
	for i, secret := range r.Secrets {
		out[i] = map[string]any{
			"name": secret.Name,
		}
	}
	return out
}

// ResolveImagePullSecrets resolves the effective image pull secrets for a cluster
// given the platform-level defaults.
func ResolveImagePullSecrets(defaults *DefaultImagePullSecrets, cluster Cluster) ResolvedImagePullSecrets {
	mode := ImagePullSecretsModeInherit
	if cluster.ImagePullSecrets != nil && cluster.ImagePullSecrets.Mode != "" {
		mode = cluster.ImagePullSecrets.Mode
	}

	switch mode {
	case ImagePullSecretsModeDisable:
		return ResolvedImagePullSecrets{
			Secrets: []ImagePullSecretReference{},
			Source:  ImagePullSecretsSourceClusterDisabled,
		}
	case ImagePullSecretsModeOverride:
		secrets := make([]ImagePullSecretReference, 0)
		if cluster.ImagePullSecrets != nil && len(cluster.ImagePullSecrets.Secrets) > 0 {
			secrets = append(secrets, cluster.ImagePullSecrets.Secrets...)
		}
		return ResolvedImagePullSecrets{
			Secrets: secrets,
			Source:  ImagePullSecretsSourceClusterOverride,
		}
	default:
		if defaults != nil && defaults.Enabled && len(defaults.Secrets) > 0 {
			secrets := make([]ImagePullSecretReference, len(defaults.Secrets))
			copy(secrets, defaults.Secrets)
			return ResolvedImagePullSecrets{
				Secrets: secrets,
				Source:  ImagePullSecretsSourceDefault,
			}
		}
		return ResolvedImagePullSecrets{
			Secrets: []ImagePullSecretReference{},
			Source:  ImagePullSecretsSourceDefaultDisabled,
		}
	}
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

type ArgoCDSelfManagedStatus string

const (
	ArgoCDSelfManagedEnabled  ArgoCDSelfManagedStatus = "enabled"
	ArgoCDSelfManagedDisabled ArgoCDSelfManagedStatus = "disabled"
)

type GitAuthMode string

const (
	GitAuthModeHTTPS     GitAuthMode = "https"
	GitAuthModeSSH       GitAuthMode = "ssh"
	GitAuthModeGitHubApp GitAuthMode = "github-app"
)

// ArgoCD defines configuration for Argo CD cluster integration and repository tracking.
type ArgoCD struct {
	// SelfManaged indicates whether Argo CD should own its own Application and can
	// update itself based on a Git state.
	// +kubebuilder:default=enabled
	// +kubebuilder:validation:Enum=enabled;disabled
	// +optional
	SelfManaged ArgoCDSelfManagedStatus `json:"selfManaged,omitempty"`

	// Repo configures the Git or OCI repository sources for Argo CD applications.
	Repo RepoProto `json:"repo"`

	// HelmRepo configures an optional Helm chart repository for Argo CD.
	// +optional
	HelmRepo *HelmRepository `json:"helmRepo,omitempty"`

	// ClusterSecrets configures spoke cluster credential provisioning into Argo CD.
	// +optional
	ClusterSecrets ClusterSecrets `json:"clusterSecrets,omitempty"`
}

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
	// +optional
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
