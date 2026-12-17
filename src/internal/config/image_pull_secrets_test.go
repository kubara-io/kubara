package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

func TestResolveImagePullSecrets(t *testing.T) {
	defaultSingle := &DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []ImagePullSecretReference{{Name: "corp-registry"}},
	}
	defaultMulti := &DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []ImagePullSecretReference{{Name: "corp-registry"}, {Name: "partner-registry"}},
	}
	defaultDisabled := &DefaultImagePullSecrets{
		Enabled: false,
	}

	tests := []struct {
		name        string
		defaults    *DefaultImagePullSecrets
		cluster     *Cluster
		wantSecrets []ImagePullSecretReference
		wantSource  ImagePullSecretsSource
	}{
		{
			name:        "omitted cluster config inherits enabled platform default",
			defaults:    defaultSingle,
			cluster:     &Cluster{Name: "hub"},
			wantSecrets: []ImagePullSecretReference{{Name: "corp-registry"}},
			wantSource:  ImagePullSecretsSourceInherited,
		},
		{
			name:        "empty cluster config inherits enabled platform default",
			defaults:    defaultSingle,
			cluster:     &Cluster{Name: "hub", Config: &ClusterConfig{}},
			wantSecrets: []ImagePullSecretReference{{Name: "corp-registry"}},
			wantSource:  ImagePullSecretsSourceInherited,
		},
		{
			name:     "explicit inherit mode inherits enabled platform default with multiple secrets",
			defaults: defaultMulti,
			cluster: &Cluster{
				Name: "hub",
				Config: &ClusterConfig{
					ImagePullSecrets: &ClusterImagePullSecrets{Mode: ImagePullSecretsModeInherit},
				},
			},
			wantSecrets: []ImagePullSecretReference{{Name: "corp-registry"}, {Name: "partner-registry"}},
			wantSource:  ImagePullSecretsSourceInherited,
		},
		{
			name:     "empty mode behaves as inherit",
			defaults: defaultSingle,
			cluster: &Cluster{
				Name: "hub",
				Config: &ClusterConfig{
					ImagePullSecrets: &ClusterImagePullSecrets{},
				},
			},
			wantSecrets: []ImagePullSecretReference{{Name: "corp-registry"}},
			wantSource:  ImagePullSecretsSourceInherited,
		},
		{
			name:        "omitted cluster imagePullSecrets with omitted platform default is disabled",
			defaults:    nil,
			cluster:     &Cluster{Name: "hub"},
			wantSecrets: []ImagePullSecretReference{},
			wantSource:  ImagePullSecretsSourceInheritedDisabled,
		},
		{
			name:     "explicit inherit mode with disabled platform default is disabled",
			defaults: defaultDisabled,
			cluster: &Cluster{
				Name: "hub",
				Config: &ClusterConfig{
					ImagePullSecrets: &ClusterImagePullSecrets{Mode: ImagePullSecretsModeInherit},
				},
			},
			wantSecrets: []ImagePullSecretReference{},
			wantSource:  ImagePullSecretsSourceInheritedDisabled,
		},
		{
			name:     "disable mode disables secrets even when platform default is enabled",
			defaults: defaultSingle,
			cluster: &Cluster{
				Name: "spoke-public",
				Config: &ClusterConfig{
					ImagePullSecrets: &ClusterImagePullSecrets{Mode: ImagePullSecretsModeDisabled},
				},
			},
			wantSecrets: []ImagePullSecretReference{},
			wantSource:  ImagePullSecretsSourceClusterDisabled,
		},
		{
			name:     "disable mode with nil platform default is disabled on cluster",
			defaults: nil,
			cluster: &Cluster{
				Name: "spoke-public",
				Config: &ClusterConfig{
					ImagePullSecrets: &ClusterImagePullSecrets{Mode: ImagePullSecretsModeDisabled},
				},
			},
			wantSecrets: []ImagePullSecretReference{},
			wantSource:  ImagePullSecretsSourceClusterDisabled,
		},
		{
			name:     "override mode uses cluster secrets when platform default is enabled",
			defaults: defaultSingle,
			cluster: &Cluster{
				Name: "spoke-private",
				Config: &ClusterConfig{
					ImagePullSecrets: &ClusterImagePullSecrets{
						Mode:    ImagePullSecretsModeOverride,
						Secrets: []ImagePullSecretReference{{Name: "spoke-registry"}},
					},
				},
			},
			wantSecrets: []ImagePullSecretReference{{Name: "spoke-registry"}},
			wantSource:  ImagePullSecretsSourceClusterOverride,
		},
		{
			name:     "override mode uses multiple cluster secrets when platform default is disabled",
			defaults: defaultDisabled,
			cluster: &Cluster{
				Name: "spoke-private",
				Config: &ClusterConfig{
					ImagePullSecrets: &ClusterImagePullSecrets{
						Mode: ImagePullSecretsModeOverride,
						Secrets: []ImagePullSecretReference{
							{Name: "spoke-primary"},
							{Name: "spoke-secondary"},
						},
					},
				},
			},
			wantSecrets: []ImagePullSecretReference{{Name: "spoke-primary"}, {Name: "spoke-secondary"}},
			wantSource:  ImagePullSecretsSourceClusterOverride,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveImagePullSecrets(tt.defaults, tt.cluster)
			assert.NotNil(t, got.Secrets, "resolved secrets must always be non-nil")
			assert.Equal(t, tt.wantSecrets, got.Secrets)
			assert.Equal(t, tt.wantSource, got.Source)

			tplVal := got.TemplateValue()
			assert.NotNil(t, tplVal, "template value must always be non-nil")
			assert.Len(t, tplVal, len(tt.wantSecrets))
			wantNames := make([]string, 0, len(tt.wantSecrets))
			for i, want := range tt.wantSecrets {
				assert.Equal(t, map[string]any{"name": want.Name}, tplVal[i])
				wantNames = append(wantNames, want.Name)
			}
			assert.Equal(t, wantNames, got.SecretNames())
		})
	}
}

func TestResolveImagePullSecrets_ReturnsDefensiveCopy(t *testing.T) {
	defaults := &DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []ImagePullSecretReference{{Name: "corp-registry"}},
	}
	got := ResolveImagePullSecrets(defaults, &Cluster{Name: "hub"})
	require.Len(t, got.Secrets, 1)
	got.Secrets[0].Name = "mutated"
	assert.Equal(t, "corp-registry", defaults.Secrets[0].Name)
}

func TestResolvedImagePullSecrets_ApplyToClusterMap(t *testing.T) {
	resolved := ResolvedImagePullSecrets{
		Secrets: []ImagePullSecretReference{{Name: "corp-registry"}},
		Source:  ImagePullSecretsSourceInherited,
	}

	t.Run("initializes config map when absent", func(t *testing.T) {
		clusterMap := map[string]any{"name": "hub"}
		resolved.ApplyToClusterMap(clusterMap)

		assert.NotContains(t, clusterMap, "imagePullSecrets")
		cfgMap, ok := clusterMap["config"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, []any{map[string]any{"name": "corp-registry"}}, cfgMap["imagePullSecrets"])
	})

	t.Run("replaces raw imagePullSecrets and preserves sibling config keys", func(t *testing.T) {
		clusterMap := map[string]any{
			"name": "hub",
			"config": map[string]any{
				"imagePullSecrets": map[string]any{"mode": "inherit"},
				"otherKey":         "keep-me",
			},
		}
		resolved.ApplyToClusterMap(clusterMap)

		assert.NotContains(t, clusterMap, "imagePullSecrets")
		cfgMap, ok := clusterMap["config"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "keep-me", cfgMap["otherKey"])
		assert.Equal(t, []any{map[string]any{"name": "corp-registry"}}, cfgMap["imagePullSecrets"])
	})
}

func TestPlatformSetupCRD_ImagePullSecretsValidation(t *testing.T) {
	maxLengthValidName := strings.Repeat("a", 253)
	tooLongName := strings.Repeat("a", 254)

	buildDoc := func(t *testing.T, mutate func(spec map[string]any)) []byte {
		t.Helper()
		instance := configInstance(t, newValidTestConfig())
		hub := instance["hub"].(map[string]any)
		delete(hub, "type")
		delete(hub, "ingressClassName")
		if mutate != nil {
			mutate(instance)
		}
		doc := map[string]any{
			"apiVersion": PlatformSetupAPIVersion,
			"kind":       PlatformSetupKind,
			"metadata":   map[string]any{"name": "platform"},
			"spec":       instance,
		}
		data, err := yaml.Marshal(doc)
		require.NoError(t, err)
		return data
	}

	tests := []struct {
		name        string
		mutate      func(spec map[string]any)
		wantErr     bool
		errContains string
	}{
		{
			name:   "both defaultImagePullSecrets and cluster imagePullSecrets omitted",
			mutate: nil,
		},
		{
			name: "spec config empty object is valid",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{}
			},
		},
		{
			name: "spec top-level defaultImagePullSecrets is rejected as unknown field",
			mutate: func(spec map[string]any) {
				spec["defaultImagePullSecrets"] = map[string]any{
					"enabled": false,
				}
			},
			wantErr:     true,
			errContains: "field is not declared by the CRD schema",
		},
		{
			name: "config.defaultImagePullSecrets empty object defaults to enabled false",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{},
				}
			},
		},
		{
			name: "config.defaultImagePullSecrets disabled without secrets",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": false,
					},
				}
			},
		},
		{
			name: "config.defaultImagePullSecrets enabled with single valid secret",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{
							map[string]any{"name": "corp-registry"},
						},
					},
				}
			},
		},
		{
			name: "config.defaultImagePullSecrets enabled with single-char valid DNS-1123 subdomain secret",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{
							map[string]any{"name": "a"},
						},
					},
				}
			},
		},
		{
			name: "config.defaultImagePullSecrets enabled with dotted DNS-1123 subdomain secret",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{
							map[string]any{"name": "corp.registry-01.example.com"},
						},
					},
				}
			},
		},
		{
			name: "config.defaultImagePullSecrets enabled with max-length 253-char DNS-1123 secret",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{
							map[string]any{"name": maxLengthValidName},
						},
					},
				}
			},
		},
		{
			name: "config.defaultImagePullSecrets enabled with more than 1 secret fails maxItems",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{
							map[string]any{"name": "corp-registry"},
							map[string]any{"name": "partner-registry"},
						},
					},
				}
			},
			wantErr:     true,
			errContains: "must have at most 1 item",
		},
		{
			name: "config.defaultImagePullSecrets enabled without secrets fails CEL",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
					},
				}
			},
			wantErr:     true,
			errContains: "secrets must contain at least one entry when enabled is true",
		},
		{
			name: "config.defaultImagePullSecrets enabled with empty secrets list fails",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{},
					},
				}
			},
			wantErr: true,
		},
		{
			name: "config.defaultImagePullSecrets disabled with secrets fails CEL",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": false,
						"secrets": []any{
							map[string]any{"name": "corp-registry"},
						},
					},
				}
			},
			wantErr:     true,
			errContains: "secrets must not be set when enabled is false",
		},
		{
			name: "config.defaultImagePullSecrets omitted enabled with secrets fails CEL",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"secrets": []any{
							map[string]any{"name": "corp-registry"},
						},
					},
				}
			},
			wantErr:     true,
			errContains: "secrets must not be set when enabled is false",
		},
		{
			name: "config.defaultImagePullSecrets duplicate secret names fails listType map",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{
							map[string]any{"name": "corp-registry"},
							map[string]any{"name": "corp-registry"},
						},
					},
				}
			},
			wantErr:     true,
			errContains: "Duplicate value",
		},
		{
			name: "config.defaultImagePullSecrets invalid uppercase DNS-1123 name fails",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{
							map[string]any{"name": "Corp-Registry"},
						},
					},
				}
			},
			wantErr: true,
		},
		{
			name: "config.defaultImagePullSecrets invalid leading hyphen DNS-1123 name fails",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{
							map[string]any{"name": "-corp-registry"},
						},
					},
				}
			},
			wantErr: true,
		},
		{
			name: "config.defaultImagePullSecrets invalid underscore DNS-1123 name fails",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{
							map[string]any{"name": "corp_registry"},
						},
					},
				}
			},
			wantErr: true,
		},
		{
			name: "config.defaultImagePullSecrets name exceeding 253 chars fails",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{
							map[string]any{"name": tooLongName},
						},
					},
				}
			},
			wantErr: true,
		},
		{
			name: "config.defaultImagePullSecrets empty name fails",
			mutate: func(spec map[string]any) {
				spec["config"] = map[string]any{
					"defaultImagePullSecrets": map[string]any{
						"enabled": true,
						"secrets": []any{
							map[string]any{"name": ""},
						},
					},
				}
			},
			wantErr: true,
		},
		{
			name: "hub config empty object is valid",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{}
			},
		},
		{
			name: "hub top-level imagePullSecrets is rejected as unknown field",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["imagePullSecrets"] = map[string]any{
					"mode": "inherit",
				}
			},
			wantErr:     true,
			errContains: "field is not declared by the CRD schema",
		},
		{
			name: "hub config.imagePullSecrets empty object defaults to mode inherit",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{},
				}
			},
		},
		{
			name: "hub config.imagePullSecrets mode inherit",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"mode": "inherit",
					},
				}
			},
		},
		{
			name: "hub config.imagePullSecrets mode disabled",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"mode": "disabled",
					},
				}
			},
		},
		{
			name: "hub config.imagePullSecrets mode override with single secret",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"mode": "override",
						"secrets": []any{
							map[string]any{"name": "hub-registry"},
						},
					},
				}
			},
		},
		{
			name: "hub config.imagePullSecrets mode override with more than 1 secret fails maxItems",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"mode": "override",
						"secrets": []any{
							map[string]any{"name": "hub-registry"},
							map[string]any{"name": "hub-mirror"},
						},
					},
				}
			},
			wantErr:     true,
			errContains: "must have at most 1 item",
		},
		{
			name: "hub config.imagePullSecrets mode override without secrets fails CEL",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"mode": "override",
					},
				}
			},
			wantErr:     true,
			errContains: "secrets must contain at least one entry when mode is override",
		},
		{
			name: "hub config.imagePullSecrets mode override with empty secrets fails",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"mode":    "override",
						"secrets": []any{},
					},
				}
			},
			wantErr: true,
		},
		{
			name: "hub config.imagePullSecrets mode inherit with secrets fails CEL",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"mode": "inherit",
						"secrets": []any{
							map[string]any{"name": "hub-registry"},
						},
					},
				}
			},
			wantErr:     true,
			errContains: "secrets must only be set when mode is override",
		},
		{
			name: "hub config.imagePullSecrets mode disabled with secrets fails CEL",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"mode": "disabled",
						"secrets": []any{
							map[string]any{"name": "hub-registry"},
						},
					},
				}
			},
			wantErr:     true,
			errContains: "secrets must only be set when mode is override",
		},
		{
			name: "hub config.imagePullSecrets omitted mode with secrets fails CEL",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"secrets": []any{
							map[string]any{"name": "hub-registry"},
						},
					},
				}
			},
			wantErr:     true,
			errContains: "secrets must only be set when mode is override",
		},
		{
			name: "hub config.imagePullSecrets legacy mode disable enum fails",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"mode": "disable",
					},
				}
			},
			wantErr: true,
		},
		{
			name: "hub config.imagePullSecrets invalid mode enum fails",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"mode": "custom",
					},
				}
			},
			wantErr: true,
		},
		{
			name: "hub config.imagePullSecrets duplicate secret names fails listType map",
			mutate: func(spec map[string]any) {
				spec["hub"].(map[string]any)["config"] = map[string]any{
					"imagePullSecrets": map[string]any{
						"mode": "override",
						"secrets": []any{
							map[string]any{"name": "dup-secret"},
							map[string]any{"name": "dup-secret"},
						},
					},
				}
			},
			wantErr:     true,
			errContains: "Duplicate value",
		},
		{
			name: "spoke top-level imagePullSecrets is rejected as unknown field",
			mutate: func(spec map[string]any) {
				spec["spokes"] = []any{
					map[string]any{
						"name":             "spoke-legacy",
						"dnsName":          "spoke-legacy.example.com",
						"services":         map[string]any{},
						"imagePullSecrets": map[string]any{"mode": "inherit"},
					},
				}
			},
			wantErr:     true,
			errContains: "field is not declared by the CRD schema",
		},
		{
			name: "spoke config.imagePullSecrets supports inherit disable and override",
			mutate: func(spec map[string]any) {
				spec["spokes"] = []any{
					map[string]any{
						"name":     "spoke-inherit",
						"dnsName":  "spoke-inherit.example.com",
						"services": map[string]any{},
						"config": map[string]any{
							"imagePullSecrets": map[string]any{"mode": "inherit"},
						},
					},
					map[string]any{
						"name":     "spoke-disable",
						"dnsName":  "spoke-disable.example.com",
						"services": map[string]any{},
						"config": map[string]any{
							"imagePullSecrets": map[string]any{"mode": "disabled"},
						},
					},
					map[string]any{
						"name":     "spoke-override",
						"dnsName":  "spoke-override.example.com",
						"services": map[string]any{},
						"config": map[string]any{
							"imagePullSecrets": map[string]any{
								"mode": "override",
								"secrets": []any{
									map[string]any{"name": "spoke-registry"},
								},
							},
						},
					},
				}
			},
		},
		{
			name: "spoke config.imagePullSecrets mode override without secrets fails CEL",
			mutate: func(spec map[string]any) {
				spec["spokes"] = []any{
					map[string]any{
						"name":     "spoke-bad",
						"dnsName":  "spoke-bad.example.com",
						"services": map[string]any{},
						"config": map[string]any{
							"imagePullSecrets": map[string]any{"mode": "override"},
						},
					},
				}
			},
			wantErr:     true,
			errContains: "secrets must contain at least one entry when mode is override",
		},
		{
			name: "spoke config.imagePullSecrets mode override with more than 1 secret fails maxItems",
			mutate: func(spec map[string]any) {
				spec["spokes"] = []any{
					map[string]any{
						"name":     "spoke-too-many",
						"dnsName":  "spoke-too-many.example.com",
						"services": map[string]any{},
						"config": map[string]any{
							"imagePullSecrets": map[string]any{
								"mode": "override",
								"secrets": []any{
									map[string]any{"name": "spoke-a"},
									map[string]any{"name": "spoke-b"},
								},
							},
						},
					},
				}
			},
			wantErr:     true,
			errContains: "must have at most 1 item",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := buildDoc(t, tt.mutate)
			cfg, err := decodePlatformSetup(data)
			if tt.wantErr {
				require.Error(t, err)
				if tt.errContains != "" {
					assert.Contains(t, err.Error(), tt.errContains)
				}
				return
			}
			require.NoError(t, err)
			require.NotNil(t, cfg)
		})
	}
}
