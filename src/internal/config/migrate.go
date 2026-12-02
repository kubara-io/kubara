package config

import (
	"fmt"
	"slices"

	"sigs.k8s.io/yaml"
)

func applyLegacyDefaults(raw map[string]any) {
	if gitops, ok := raw["gitops"].(map[string]any); ok {
		setDefault(gitops, "engine", string(GitOpsEngineArgoCD))
		setDefault(gitops, "selfManaged", string(GitOpsSelfManagedEnabled))
		if repo, ok := gitops["repo"].(map[string]any); ok {
			for _, protocol := range []string{"https", "oci", "git"} {
				repositoryType, ok := repo[protocol].(map[string]any)
				if !ok {
					continue
				}
				for _, name := range []string{"configs", "components"} {
					repository, ok := repositoryType[name].(map[string]any)
					if ok {
						setDefault(repository, "path", "")
						setDefault(repository, "targetRevision", "main")
					}
				}
			}
		}
	}

	if hub, ok := raw["hub"].(map[string]any); ok {
		applyLegacyClusterDefaults(hub)
	}

	spokes, _ := raw["spokes"].([]any)
	for _, value := range spokes {
		spoke, ok := value.(map[string]any)
		if !ok {
			continue
		}
		applyLegacyClusterDefaults(spoke)
	}
}

func applyLegacyClusterDefaults(cluster map[string]any) {
	setDefault(cluster, "stage", "dev")

	networking, ok := cluster["networking"].(map[string]any)
	if !ok {
		cluster["networking"] = map[string]any{
			"type": "ingress",
			"ingress": map[string]any{
				"className": "traefik",
			},
		}
	} else {
		setDefault(networking, "type", "ingress")
		if networking["type"] == "ingress" {
			ingress, ok := networking["ingress"].(map[string]any)
			if !ok {
				networking["ingress"] = map[string]any{"className": "traefik"}
			} else {
				setDefault(ingress, "className", "traefik")
			}
		}
	}

	if terraform, ok := cluster["terraform"].(map[string]any); ok {
		setDefault(terraform, "provider", string(TerraformProviderNone))
		setDefault(terraform, "kubernetesType", "ske")
	}
}

func setDefault(object map[string]any, key string, value any) {
	current, exists := object[key]
	if !exists || current == nil || current == "" {
		object[key] = value
	}
}

func platformSetupDocument(cfg *Config, name string) ([]byte, error) {
	if name == "" {
		name = "platform"
	}
	cleanCfg := *cfg
	cleanCfg.Hub.Type = ""
	cleanCfg.Hub.IngressClassName = ""
	if len(cfg.Spokes) > 0 {
		cleanCfg.Spokes = slices.Clone(cfg.Spokes)
		for i := range cleanCfg.Spokes {
			cleanCfg.Spokes[i].Type = ""
			cleanCfg.Spokes[i].IngressClassName = ""
		}
	}

	document := map[string]any{
		"apiVersion": PlatformSetupAPIVersion,
		"kind":       PlatformSetupKind,
		"metadata":   map[string]any{"name": name},
		"spec":       &cleanCfg,
	}
	out, err := yaml.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("marshal PlatformSetup: %w", err)
	}
	return out, nil
}
