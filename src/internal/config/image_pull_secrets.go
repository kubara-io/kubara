package config

import "slices"

// ImagePullSecretsSource describes where a cluster's effective image pull secrets were resolved from.
type ImagePullSecretsSource string

const (
	ImagePullSecretsSourceInherited         ImagePullSecretsSource = "inherited from platform default"
	ImagePullSecretsSourceInheritedDisabled ImagePullSecretsSource = "disabled (inherited from platform default)"
	ImagePullSecretsSourceClusterDisabled   ImagePullSecretsSource = "disabled on cluster"
	ImagePullSecretsSourceClusterOverride   ImagePullSecretsSource = "overridden on cluster"
)

// ResolvedImagePullSecrets holds the effective image pull secrets and resolution source for a cluster.
type ResolvedImagePullSecrets struct {
	Secrets []ImagePullSecretReference
	Source  ImagePullSecretsSource
}

// SecretNames returns the ordered list of resolved secret names.
func (r ResolvedImagePullSecrets) SecretNames() []string {
	names := make([]string, 0, len(r.Secrets))
	for _, secret := range r.Secrets {
		names = append(names, secret.Name)
	}
	return names
}

// TemplateValue returns the template-safe representation of the resolved secrets:
// always a non-nil slice of {"name": "..."} maps.
func (r ResolvedImagePullSecrets) TemplateValue() []any {
	out := make([]any, 0, len(r.Secrets))
	for _, secret := range r.Secrets {
		out = append(out, map[string]any{
			"name": secret.Name,
		})
	}
	return out
}

// ApplyToClusterMap sets clusterMap["config"]["imagePullSecrets"] to the resolved
// template value, initializing the "config" object if absent and replacing any raw config object.
func (r ResolvedImagePullSecrets) ApplyToClusterMap(clusterMap map[string]any) {
	cfgMap, ok := clusterMap["config"].(map[string]any)
	if !ok || cfgMap == nil {
		cfgMap = map[string]any{}
		clusterMap["config"] = cfgMap
	}
	cfgMap["imagePullSecrets"] = r.TemplateValue()
}

// ResolveImagePullSecrets determines the effective image pull secrets for a cluster
// given the optional platform-wide defaultImagePullSecrets configuration.
func ResolveImagePullSecrets(defaults *DefaultImagePullSecrets, cluster *Cluster) ResolvedImagePullSecrets {
	var clusterPullSecrets *ClusterImagePullSecrets
	if cluster != nil && cluster.Config != nil {
		clusterPullSecrets = cluster.Config.ImagePullSecrets
	}

	mode := ImagePullSecretsModeInherit
	if clusterPullSecrets != nil && clusterPullSecrets.Mode != "" {
		mode = clusterPullSecrets.Mode
	}

	switch mode {
	case ImagePullSecretsModeDisabled:
		return ResolvedImagePullSecrets{
			Secrets: []ImagePullSecretReference{},
			Source:  ImagePullSecretsSourceClusterDisabled,
		}
	case ImagePullSecretsModeOverride:
		if clusterPullSecrets != nil && len(clusterPullSecrets.Secrets) > 0 {
			return ResolvedImagePullSecrets{
				Secrets: slices.Clone(clusterPullSecrets.Secrets),
				Source:  ImagePullSecretsSourceClusterOverride,
			}
		}
		return ResolvedImagePullSecrets{
			Secrets: []ImagePullSecretReference{},
			Source:  ImagePullSecretsSourceClusterOverride,
		}
	default:
		if defaults != nil && defaults.Enabled && len(defaults.Secrets) > 0 {
			return ResolvedImagePullSecrets{
				Secrets: slices.Clone(defaults.Secrets),
				Source:  ImagePullSecretsSourceInherited,
			}
		}
		return ResolvedImagePullSecrets{
			Secrets: []ImagePullSecretReference{},
			Source:  ImagePullSecretsSourceInheritedDisabled,
		}
	}
}
