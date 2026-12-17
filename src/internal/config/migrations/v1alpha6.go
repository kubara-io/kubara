package migrations

import (
	"fmt"

	"github.com/rs/zerolog/log"
)

const DefaultImagePullSecretName = "image-pull-secret"

func ensureDefaultImagePullSecrets(spec map[string]any) {
	var platformConfig map[string]any
	if raw, exists := spec["config"]; !exists || raw == nil {
		platformConfig = map[string]any{}
		spec["config"] = platformConfig
	} else {
		var ok bool
		platformConfig, ok = raw.(map[string]any)
		if !ok {
			return
		}
	}

	if existing, exists := platformConfig["defaultImagePullSecrets"]; exists && existing != nil {
		return
	}
	platformConfig["defaultImagePullSecrets"] = map[string]any{
		"enabled": true,
		"secrets": []any{
			map[string]any{
				"name": DefaultImagePullSecretName,
			},
		},
	}
}

// migrateV1Alpha6Config migrates v1alpha6 configurations to the v1alpha7 schema.
// It moves clusters[].argocd from the hub cluster to a top-level gitops configuration,
// promotes the hub cluster to top-level hub, moves spoke clusters to top-level spokes,
// removes the argocd and type keys from all clusters, removes the clusters key, and
// initializes config.defaultImagePullSecrets when absent.
func migrateV1Alpha6Config(config map[string]any) error {
	log.Info().Msg("migrating config from v1alpha6 format to v1alpha7")

	clustersRaw, hasClusters := config["clusters"]
	if !hasClusters {
		if _, hasHub := config["hub"]; hasHub {
			if hub, ok := config["hub"].(map[string]any); ok {
				delete(hub, "argocd")
				delete(hub, "type")
			}
			if spokes, ok := config["spokes"].([]any); ok {
				for _, item := range spokes {
					if spoke, ok := item.(map[string]any); ok {
						delete(spoke, "argocd")
						delete(spoke, "type")
					}
				}
			}
			ensureDefaultImagePullSecrets(config)
			config["version"] = ConfigVersionV1Alpha7
			return nil
		}
		return fmt.Errorf("no clusters found to migrate to hub and spokes")
	}

	clusters, ok := clustersRaw.([]any)
	if !ok || len(clusters) == 0 {
		return fmt.Errorf("no clusters found to migrate to hub and spokes")
	}

	var hubCluster map[string]any
	spokes := make([]any, 0, len(clusters)-1)

	for i, item := range clusters {
		cluster, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("clusters[%d] must be an object", i)
		}
		clusterType, _ := cluster["type"].(string)
		switch clusterType {
		case "hub", "":
			if hubCluster != nil {
				return fmt.Errorf("multiple hub clusters found; exactly one hub cluster is required")
			}
			hubCluster = cluster
		case "spoke":
			spokes = append(spokes, cluster)
		default:
			return fmt.Errorf("%s has invalid type %q; expected \"hub\" or \"spoke\"", clusterLabel(cluster, i), clusterType)
		}
	}

	if hubCluster == nil {
		return fmt.Errorf("no hub cluster found; exactly one hub cluster is required")
	}

	// If gitops is not already set, migrate argocd from the hub cluster.
	if _, hasGitOps := config["gitops"]; !hasGitOps {
		hubArgoCD, ok := hubCluster["argocd"].(map[string]any)
		if !ok || hubArgoCD == nil {
			return fmt.Errorf("no argocd configuration found on hub cluster to migrate to top-level gitops")
		}

		gitops := map[string]any{
			"engine": "argocd",
			"clusterSecrets": map[string]any{
				"provider": "external-secrets",
			},
		}
		if selfManaged, ok := hubArgoCD["selfManaged"]; ok {
			gitops["selfManaged"] = selfManaged
		}
		if repo, ok := hubArgoCD["repo"]; ok {
			gitops["repo"] = repo
		}
		if helmRepo, ok := hubArgoCD["helmRepo"]; ok {
			gitops["helmRepo"] = helmRepo
		}
		if clusterSecrets, ok := hubArgoCD["clusterSecrets"]; ok {
			gitops["clusterSecrets"] = clusterSecrets
		}
		config["gitops"] = gitops
	}

	// Remove argocd and type keys from hub and spokes
	delete(hubCluster, "argocd")
	delete(hubCluster, "type")
	for _, item := range spokes {
		spoke := item.(map[string]any)
		delete(spoke, "argocd")
		delete(spoke, "type")
	}

	config["hub"] = hubCluster
	if len(spokes) > 0 {
		config["spokes"] = spokes
	} else {
		delete(config, "spokes")
	}
	delete(config, "clusters")
	ensureDefaultImagePullSecrets(config)

	config["version"] = ConfigVersionV1Alpha7
	return nil
}
