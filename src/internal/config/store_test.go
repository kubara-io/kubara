package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/kubara-io/kubara/internal/catalog"
	"github.com/kubara-io/kubara/internal/service"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.yaml.in/yaml/v4"
	k8syaml "sigs.k8s.io/yaml"
)

// Helper function to create a valid test config
func newValidTestConfig() *Config {
	return &Config{
		BootstrapCatalog: testBootstrapCatalogPtr(),
		GitOps: &GitOps{
			Engine:      GitOpsEngineArgoCD,
			SelfManaged: ArgoCDSelfManagedEnabled,
			Repo: RepoProto{
				AuthMode: GitAuthModeHTTPS,
				Git: &RepoType{
					Configs: Repository{
						URL:            "https://github.com/example/configs.git",
						TargetRevision: "main",
					},
					Components: Repository{
						URL:            "https://github.com/example/components.git",
						TargetRevision: "main",
					},
				},
			},
			ClusterSecrets: ClusterSecrets{
				Provider: ClusterSecretsProviderAutoRotator,
			},
		},
		Hub: Cluster{
			Name:  "test-cluster",
			Stage: "dev",
			Networking: ClusterNetworking{
				Type: NetworkingIngress,
				Ingress: &IngressNetworking{
					ClassName: "traefik",
				},
			},
			Type:     Hub,
			DNSName:  "test-cluster.example.com",
			Catalogs: testClusterCatalogs(),
			Terraform: &Terraform{
				Provider:          "stackit",
				ProjectID:         "00000000-0000-0000-0000-000000000000",
				KubernetesType:    "ske",
				KubernetesVersion: "1.34",
				DNS: DNS{
					Name:  "example.com",
					Email: "dns@example.com",
				},
			},
			Services: service.Services{
				"cert-manager": {Status: service.StatusEnabled, Config: service.Config{"clusterIssuer": map[string]any{"name": "letsencrypt-prod", "email": "dns@example.com", "server": "https://acme-v02.api.letsencrypt.org/directory"}}},
			},
		},
	}
}

func createLoadedConfigStore(t *testing.T, cfg *Config) *ConfigStore {
	t.Helper()

	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.yaml")
	configYAML, err := platformSetupDocument(cfg, "platform")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(configPath, configYAML, 0o644))

	cs := NewConfigStore(tempDir, configPath, catalog.LoadOptions{})
	require.NoError(t, cs.Load())

	return cs
}

func TestValidateProviderKubernetesTypes(t *testing.T) {
	tests := []struct {
		name           string
		provider       TerraformProvider
		kubernetesType string
		wantErr        bool
		errContains    string
	}{
		{name: "stackit supports ske", provider: TerraformProviderStackit, kubernetesType: "ske"},
		{name: "stackit supports edge", provider: TerraformProviderStackit, kubernetesType: "edge"},
		{name: "t-cloud-public supports cce", provider: TerraformProviderTCloudPublic, kubernetesType: "cce"},
		{name: "stackit rejects cce", provider: TerraformProviderStackit, kubernetesType: "cce", wantErr: true, errContains: "stackit supports kubernetesType ske or edge"},
		{name: "t-cloud-public rejects ske", provider: TerraformProviderTCloudPublic, kubernetesType: "ske", wantErr: true, errContains: "t-cloud-public supports kubernetesType cce"},
		{name: "t-cloud-public rejects edge", provider: TerraformProviderTCloudPublic, kubernetesType: "edge", wantErr: true, errContains: "t-cloud-public supports kubernetesType cce"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := newValidTestConfig()
			cfg.Hub.Terraform.Provider = tt.provider
			cfg.Hub.Terraform.KubernetesType = tt.kubernetesType

			doc, err := platformSetupDocument(cfg, "platform")
			require.NoError(t, err)
			_, err = decodePlatformSetup(doc)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errContains)
				return
			}

			assert.NoError(t, err)
		})
	}
}

func TestConfigStore_LoadNetworking(t *testing.T) {
	gateway := &service.GatewayReference{Name: "edge", Namespace: "networking"}
	for _, tt := range []struct {
		name           string
		networking     ClusterNetworking
		serviceGateway *service.GatewayReference
		wantErr        string
	}{
		{name: "omitted networking"},
		{
			name:       "empty networking",
			networking: ClusterNetworking{},
		},
		{
			name: "custom ingress",
			networking: ClusterNetworking{
				Type: NetworkingIngress,
				Ingress: &IngressNetworking{
					ClassName: "custom",
				},
			},
		},
		{
			name: "unknown type",
			networking: ClusterNetworking{
				Type: "unknown",
			},
			wantErr: "networking.type",
		},
		{
			name: "gateway",
			networking: ClusterNetworking{
				Type:    NetworkingGateway,
				Gateway: gateway,
			},
		},
		{
			name: "gateway listener",
			networking: ClusterNetworking{
				Type: NetworkingGateway,
				Gateway: &service.GatewayReference{
					Name:        "edge",
					Namespace:   "networking",
					SectionName: "https",
				},
			},
		},
		{
			name: "missing gateway",
			networking: ClusterNetworking{
				Type: NetworkingGateway,
			},
			wantErr: "networking.gateway is required",
		},
		{
			name: "missing gateway name",
			networking: ClusterNetworking{
				Type: NetworkingGateway,
				Gateway: &service.GatewayReference{
					Namespace: "networking",
				},
			},
			wantErr: "name",
		},
		{
			name: "missing gateway namespace",
			networking: ClusterNetworking{
				Type: NetworkingGateway,
				Gateway: &service.GatewayReference{
					Name: "edge",
				},
			},
			wantErr: "namespace",
		},
		{
			name: "ingress selected with both blocks",
			networking: ClusterNetworking{
				Type: NetworkingIngress,
				Ingress: &IngressNetworking{
					ClassName: "custom",
				},
				Gateway: gateway,
			},
		},
		{
			name: "gateway selected with both blocks",
			networking: ClusterNetworking{
				Type: NetworkingGateway,
				Ingress: &IngressNetworking{
					ClassName: "custom",
				},
				Gateway: gateway,
			},
		},
		{
			name: "gateway presence does not select type",
			networking: ClusterNetworking{
				Gateway: gateway,
			},
		},
		{
			name: "service gateway override",
			networking: ClusterNetworking{
				Type:    NetworkingGateway,
				Gateway: gateway,
			},
			serviceGateway: gateway,
		},
		{
			name: "incomplete service gateway",
			networking: ClusterNetworking{
				Type:    NetworkingGateway,
				Gateway: gateway,
			},
			serviceGateway: &service.GatewayReference{
				Name: "private",
			},
			wantErr: "namespace",
		},
		{
			name: "service gateway with ingress selected",
			networking: ClusterNetworking{
				Type:    NetworkingIngress,
				Gateway: gateway,
			},
			serviceGateway: gateway,
			wantErr:        "requires networking.type gateway",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := newValidTestConfig()
			cfg.Hub.Networking = tt.networking
			svc := cfg.Hub.Services["cert-manager"]
			svc.Networking = &service.Networking{Gateway: tt.serviceGateway}
			cfg.Hub.Services["cert-manager"] = svc
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			data, err := platformSetupDocument(cfg, "platform")
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, data, 0600))
			store := NewConfigStore(dir, path, catalog.LoadOptions{})
			err = store.Load()
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			loaded := store.GetConfig().Hub
			wantType := NetworkingIngress
			if tt.networking.Type != "" {
				wantType = tt.networking.Type
			}
			assert.Equal(t, wantType, loaded.Networking.Type)
			// Catalog serialization retains the legacy input only when an Ingress block exists.
			instance := configInstance(t, store.GetConfig())["hub"].(map[string]any)
			if loaded.Networking.Ingress != nil {
				assert.Equal(t, loaded.Networking.Ingress.ClassName, instance["ingressClassName"])
			} else {
				assert.NotContains(t, instance, "ingressClassName")
			}
			assert.Equal(t, tt.serviceGateway, loaded.Services["cert-manager"].Networking.Gateway)
			require.NoError(t, store.SaveToFile())
			saved, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.NotContains(t, string(saved), "ingressClassName:")
			assert.Equal(t, loaded.IngressClassName, store.GetConfig().Hub.IngressClassName)
			store = NewConfigStore(dir, path, catalog.LoadOptions{})
			require.NoError(t, store.Load())
			assert.Equal(t, loaded.Networking, store.GetConfig().Hub.Networking)
		})
	}
}

func configInstance(t *testing.T, cfg *Config) map[string]any {
	t.Helper()

	data, err := json.Marshal(cfg)
	require.NoError(t, err)

	var instance map[string]any
	require.NoError(t, json.Unmarshal(data, &instance))
	return instance
}

func legacyClustersInstance(t *testing.T, cfg *Config, version string) map[string]any {
	t.Helper()

	instance := configInstance(t, cfg)
	hub := instance["hub"].(map[string]any)
	hub["type"] = Hub
	if cfg.GitOps != nil {
		argoBytes, err := json.Marshal(ArgoCD{
			SelfManaged:    cfg.GitOps.SelfManaged,
			Repo:           cfg.GitOps.Repo,
			HelmRepo:       cfg.GitOps.HelmRepo,
			ClusterSecrets: cfg.GitOps.ClusterSecrets,
		})
		require.NoError(t, err)
		var argoMap map[string]any
		require.NoError(t, json.Unmarshal(argoBytes, &argoMap))
		hub["argocd"] = argoMap
	}
	clusters := []any{hub}
	if spokes, ok := instance["spokes"].([]any); ok {
		for _, item := range spokes {
			spoke := item.(map[string]any)
			spoke["type"] = Spoke
			clusters = append(clusters, spoke)
		}
	}
	delete(instance, "hub")
	delete(instance, "spokes")
	delete(instance, "gitops")
	instance["version"] = version
	instance["clusters"] = clusters
	return instance
}

func TestConfigStore_MigrateIngressClassName(t *testing.T) {
	cfg := newValidTestConfig()
	cfg.Hub.Networking = ClusterNetworking{}
	cfg.Hub.IngressClassName = "custom"
	rawConfig := legacyClustersInstance(t, cfg, ConfigVersionV1Alpha5)
	delete(rawConfig["clusters"].([]any)[0].(map[string]any), "networking")
	data, err := yaml.Marshal(rawConfig)
	require.NoError(t, err)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, data, 0600))
	store := NewConfigStore(dir, path, catalog.LoadOptions{})
	require.NoError(t, store.Load())
	cluster := store.GetConfig().Hub
	assert.Equal(t, NetworkingIngress, cluster.Networking.Type)
	assert.Equal(t, "custom", cluster.Networking.Ingress.ClassName)
	assert.Equal(t, "custom", cluster.IngressClassName)
	saved, err := os.ReadFile(store.GetFilepath())
	require.NoError(t, err)
	assert.NotContains(t, string(saved), "ingressClassName:")
	store = NewConfigStore(dir, path, catalog.LoadOptions{})
	require.NoError(t, store.Load())
	assert.Equal(t, "custom", store.GetConfig().Hub.IngressClassName)

	// Reintroducing even the same legacy value after migration must fail.
	var raw map[string]any
	require.NoError(t, yaml.Unmarshal(saved, &raw))
	spec := raw["spec"].(map[string]any)
	spec["hub"].(map[string]any)["ingressClassName"] = "custom"
	edited, err := yaml.Marshal(raw)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(store.GetFilepath(), edited, 0600))
	store = NewConfigStore(dir, path, catalog.LoadOptions{})
	require.Error(t, store.Load())
	unchanged, err := os.ReadFile(store.GetFilepath())
	require.NoError(t, err)
	assert.Equal(t, edited, unchanged)
}

func TestConfigStore_RejectReintroducedIngressClassName(t *testing.T) {
	for _, version := range []string{ConfigVersionV1Alpha5, ConfigVersionV1Alpha6} {
		for _, value := range []any{"custom", "traefik", "", nil} {
			t.Run(fmt.Sprintf("%s/value_%v", version, value), func(t *testing.T) {
				cfg := newValidTestConfig()
				instance := legacyClustersInstance(t, cfg, version)
				cluster := instance["clusters"].([]any)[0].(map[string]any)
				cluster["ingressClassName"] = value
				// New configs must reject the legacy field even without networking.
				if version == ConfigVersionV1Alpha6 {
					delete(cluster, "networking")
				}
				data, err := yaml.Marshal(instance)
				require.NoError(t, err)
				dir := t.TempDir()
				path := filepath.Join(dir, "config.yaml")
				require.NoError(t, os.WriteFile(path, data, 0600))
				store := NewConfigStore(dir, path, catalog.LoadOptions{})
				require.ErrorContains(t, store.Load(), "invalid keys: ingressClassName")
				unchanged, err := os.ReadFile(path)
				require.NoError(t, err)
				assert.Equal(t, data, unchanged)
			})
		}
	}
}

// Helper function to deep copy a config
func deepCopyConfig(c *Config) *Config {
	newConfig := *c
	if len(c.Spokes) > 0 {
		newConfig.Spokes = make([]SpokeCluster, len(c.Spokes))
		copy(newConfig.Spokes, c.Spokes)
	}
	return &newConfig
}

func TestConfigStore_Load(t *testing.T) {
	tempDir := t.TempDir()

	expectedConfig := newValidTestConfig()

	validYAML, err := platformSetupDocument(expectedConfig, "platform")
	require.NoError(t, err, "Failed to marshal valid config to YAML")

	validFilepath := filepath.Join(tempDir, "valid_config.yaml")
	require.NoError(t, os.WriteFile(validFilepath, validYAML, 0644), "Failed to create valid config file")

	// Malformed YAML syntax
	invalidYAML := `clusters: [name: invalid`
	invalidYAMLFilepath := filepath.Join(tempDir, "invalid_yaml.yaml")
	require.NoError(t, os.WriteFile(invalidYAMLFilepath, []byte(invalidYAML), 0644), "Failed to create invalid yaml file")

	// Valid YAML but wrong data types (name should be string, not int)
	mismatchYAML := `
clusters:
  - name: 12345
    stage: dev
    type: hub
    dnsName: test-cluster.example.com
    ingressClassName: traefik
    terraform:
      projectId: "00000000-0000-0000-0000-000000000000"
    argocd: {}
    services: {}
`
	mismatchFilepath := filepath.Join(tempDir, "mismatch.yaml")
	require.NoError(t, os.WriteFile(mismatchFilepath, []byte(mismatchYAML), 0644), "Failed to create mismatch config file")

	tests := []struct {
		name       string
		filepath   string
		wantConfig *Config
		wantErr    bool
	}{
		{
			name:       "Success: Correctly loads a valid config file",
			filepath:   validFilepath,
			wantConfig: expectedConfig,
			wantErr:    false,
		},
		{
			name:     "Error: File does not exist",
			filepath: filepath.Join(tempDir, "non_existent_file.yaml"),
			wantErr:  true,
		},
		{
			name:     "Error: File has invalid YAML format",
			filepath: invalidYAMLFilepath,
			wantErr:  true,
		},
		{
			name:     "Error: File has data type mismatch",
			filepath: mismatchFilepath,
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := NewConfigStore(".", tt.filepath, testCatalogLoadOptions())
			err := cs.Load()

			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				tt.wantConfig.Hub.IngressClassName = tt.wantConfig.Hub.Networking.Ingress.ClassName
				assert.Equal(t, tt.wantConfig, cs.GetConfig())
			}
		})
	}
}

func TestConfigStore_LoadRejectsLegacyMigrationConflicts(t *testing.T) {
	tests := []struct {
		name        string
		servicesYML string
		wantErrs    []string
	}{
		{
			name: "duplicate canonical service names",
			servicesYML: `
      certManager:
        status: enabled
      cert-manager:
        status: enabled
`,
			wantErrs: []string{
				"conflicting keys",
				`"certManager"`,
				`"cert-manager"`,
				`canonical service "cert-manager"`,
			},
		},
		{
			name: "cert-manager clusterIssuer conflict",
			servicesYML: `
      certManager:
        status: enabled
        clusterIssuer:
          name: letsencrypt-staging
        config:
          clusterIssuer:
            name: letsencrypt-prod
`,
			wantErrs: []string{"both legacy clusterIssuer and config.clusterIssuer"},
		},
		{
			name: "storage class conflict",
			servicesYML: `
      loki:
        status: enabled
        storageClassName: logs-rwo
        storage:
          className: already-set
`,
			wantErrs: []string{"both legacy storageClassName and storage.className"},
		},
		{
			name: "ingress annotations conflict",
			servicesYML: `
      oauth2Proxy:
        status: enabled
        ingress:
          annotations:
            foo: bar
        networking:
          annotations:
            custom: value
`,
			wantErrs: []string{"both legacy ingress.annotations and networking.annotations"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			legacyYAML := fmt.Sprintf(`
clusters:
  - name: legacy-cluster
    dnsName: legacy.example.com
    argocd:
      repo:
        https:
          configs:
            url: "https://github.com/customer/repo.git"
          components:
            url: "https://github.com/managed/repo.git"
    services:%s`, tt.servicesYML)

			configPath := filepath.Join(t.TempDir(), "legacy-conflict.yaml")
			require.NoError(t, os.WriteFile(configPath, []byte(legacyYAML), 0644))

			cs := NewConfigStore(".", configPath, testCatalogLoadOptions())
			err := cs.Load()
			require.Error(t, err)
			for _, wantErr := range tt.wantErrs {
				assert.ErrorContains(t, err, wantErr)
			}
		})
	}
}

func TestPlatformSetupValidatesCoreConfig(t *testing.T) {
	validConfig := newValidTestConfig()

	// Test required field validation
	invalidConfigMissingField := deepCopyConfig(validConfig)
	invalidConfigMissingField.Hub.Name = ""

	// Test pattern validation (version format)
	invalidConfigPatternMismatch := deepCopyConfig(validConfig)
	clonedTerraformPattern := *invalidConfigPatternMismatch.Hub.Terraform
	clonedTerraformPattern.KubernetesVersion = "not-a-valid-version"
	invalidConfigPatternMismatch.Hub.Terraform = &clonedTerraformPattern

	invalidConfigProviderEnumMismatch := deepCopyConfig(validConfig)
	clonedTerraformProvider := *invalidConfigProviderEnumMismatch.Hub.Terraform
	clonedTerraformProvider.Provider = TerraformProvider("unknown")
	invalidConfigProviderEnumMismatch.Hub.Terraform = &clonedTerraformProvider

	// Test format validation (email)
	invalidConfigFormatMismatch := deepCopyConfig(validConfig)
	clonedTerraform := *invalidConfigFormatMismatch.Hub.Terraform
	clonedTerraform.DNS.Email = "not-an-email"
	invalidConfigFormatMismatch.Hub.Terraform = &clonedTerraform

	// Terraform is optional at the cluster level
	validConfigWithoutTerraform := deepCopyConfig(validConfig)
	validConfigWithoutTerraform.Hub.Terraform = nil

	// But if Terraform is present, its required fields must be set
	invalidConfigMissingTerraformField := deepCopyConfig(validConfig)
	clonedTerraformMissing := *invalidConfigMissingTerraformField.Hub.Terraform
	clonedTerraformMissing.ProjectID = ""
	invalidConfigMissingTerraformField.Hub.Terraform = &clonedTerraformMissing

	// Spoke name must not collide with hub name
	invalidConfigSpokeDuplicatesHub := deepCopyConfig(validConfig)
	duplicateSpoke := SpokeCluster{Cluster: invalidConfigSpokeDuplicatesHub.Hub}
	duplicateSpoke.DNSName = "spoke-dup.example.com"
	invalidConfigSpokeDuplicatesHub.Spokes = []SpokeCluster{duplicateSpoke}

	// Valid config with spoke and gitopsOverrides
	validConfigWithSpokeOverrides := deepCopyConfig(validConfig)
	spokeWithOverrides := SpokeCluster{
		Cluster: validConfigWithSpokeOverrides.Hub,
		GitOpsOverrides: &GitOpsOverrides{
			TargetRevision: "staging",
			Path:           "clusters/spoke-1",
		},
	}
	spokeWithOverrides.Name = "spoke-staging"
	spokeWithOverrides.DNSName = "spoke-staging.example.com"
	spokeWithOverrides.Terraform = nil
	validConfigWithSpokeOverrides.Spokes = []SpokeCluster{spokeWithOverrides}

	tests := []struct {
		name    string
		config  *Config
		wantErr bool
	}{
		{
			name:    "valid_config_should_pass_validation",
			config:  validConfig,
			wantErr: false,
		},
		{
			name:    "valid_config_without_terraform_should_pass_validation",
			config:  validConfigWithoutTerraform,
			wantErr: false,
		},
		{
			name:    "valid_config_with_spoke_and_gitops_overrides",
			config:  validConfigWithSpokeOverrides,
			wantErr: false,
		},
		{
			name:    "invalid_config_should_fail_on_missing_required_field",
			config:  invalidConfigMissingField,
			wantErr: true,
		},
		{
			name:    "invalid_config_should_fail_on_pattern_mismatch",
			config:  invalidConfigPatternMismatch,
			wantErr: true,
		},
		{
			name:    "invalid_config_should_fail_on_provider_enum_mismatch",
			config:  invalidConfigProviderEnumMismatch,
			wantErr: true,
		},
		{
			name:    "invalid_config_should_fail_on_format_mismatch",
			config:  invalidConfigFormatMismatch,
			wantErr: true,
		},
		{
			name:    "invalid_config_should_fail_on_missing_terraform_required_field",
			config:  invalidConfigMissingTerraformField,
			wantErr: true,
		},
		{
			name:    "invalid_config_spoke_duplicates_hub_name",
			config:  invalidConfigSpokeDuplicatesHub,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			document, err := platformSetupDocument(tt.config, "platform")
			require.NoError(t, err)
			_, err = decodePlatformSetup(document)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestConfigStore_SaveToFile(t *testing.T) {
	testConfig := &Config{
		Hub: Cluster{
			Name: "prod-cluster",
			Networking: ClusterNetworking{
				Type: NetworkingIngress,
				Ingress: &IngressNetworking{
					ClassName: "traefik",
				},
			},
			Stage:   "production",
			DNSName: "prod.example.com",
			Terraform: &Terraform{
				ProjectID: "00000000-0000-0000-0000-000000000000",
			},
			Services: service.Services{},
		},
	}

	tempDir := t.TempDir()

	successfulFilepath := filepath.Join(tempDir, "config.yaml")

	// Create a read-only directory to test permission errors
	readOnlyDir := filepath.Join(tempDir, "readonly_dir")
	require.NoError(t, os.Mkdir(readOnlyDir, 0755))
	require.NoError(t, os.Chmod(readOnlyDir, 0555))
	permissionErrorFilepath := filepath.Join(readOnlyDir, "config.yaml")

	type fields struct {
		filepath string
		config   *Config
	}
	tests := []struct {
		name      string
		fields    fields
		wantErr   assert.ErrorAssertionFunc
		postCheck func(t *testing.T, filepath string)
	}{
		{
			name: "Success: Correctly saves a valid config to a new file",
			fields: fields{
				filepath: successfulFilepath,
				config:   testConfig,
			},
			wantErr: assert.NoError,
			postCheck: func(t *testing.T, filepath string) {
				assert.FileExists(t, filepath)

				savedBytes, err := os.ReadFile(filepath)
				require.NoError(t, err, "Failed to read the newly saved file")

				var document map[string]any
				require.NoError(t, yaml.Unmarshal(savedBytes, &document))
				assert.Equal(t, PlatformSetupAPIVersion, document["apiVersion"])
				assert.Equal(t, PlatformSetupKind, document["kind"])
				assert.Equal(t, "platform", document["metadata"].(map[string]any)["name"])

				var doc struct {
					Spec Config `json:"spec"`
				}
				require.NoError(t, k8syaml.Unmarshal(savedBytes, &doc))
				assert.Equal(t, *testConfig, doc.Spec)
			},
		},
		{
			name: "Error: Fails when trying to save to a read-only directory",
			fields: fields{
				filepath: permissionErrorFilepath,
				config:   testConfig,
			},
			wantErr: assert.Error,
			postCheck: func(t *testing.T, filepath string) {
				assert.NoFileExists(t, filepath)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := &ConfigStore{
				filepath: tt.fields.filepath,
				config:   tt.fields.config,
			}

			err := cs.SaveToFile()
			tt.wantErr(t, err, fmt.Sprintf("SaveToFile() with filepath %s", tt.fields.filepath))

			if tt.postCheck != nil {
				tt.postCheck(t, tt.fields.filepath)
			}
		})
	}
}

func TestConfigStore_GetFilepath(t *testing.T) {
	type fields struct {
		filepath string
		config   *Config
	}
	tests := []struct {
		name   string
		fields fields
		want   string
	}{
		{
			name: "Success: Correctly gets the filepath",
			fields: fields{
				filepath: "some-file.yaml",
				config:   &Config{},
			},
			want: "some-file.yaml",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := &ConfigStore{
				filepath: tt.fields.filepath,
				config:   tt.fields.config,
			}
			assert.Equalf(t, tt.want, cs.GetFilepath(), "GetFilepath()")
		})
	}
}

func TestConfigStore_LoadAppliesDefaultsPerClusterCatalog(t *testing.T) {
	cfg := newValidTestConfig()
	cfg.Hub.Catalogs = []string{testGeneralCatalogPath}
	cfg.Hub.Services = service.Services{}

	secondCluster := SpokeCluster{Cluster: cfg.Hub}
	secondCluster.Name = "logging-cluster"
	secondCluster.DNSName = "logging.example.com"
	secondCluster.Catalogs = []string{testCustomCatalogPath}
	secondCluster.Services = service.Services{}
	secondCluster.Type = Spoke
	cfg.Spokes = append(cfg.Spokes, secondCluster)

	cs := createLoadedConfigStore(t, cfg)

	require.Len(t, cs.GetConfig().Spokes, 1)
	assert.Contains(t, cs.GetConfig().Hub.Services, "cert-manager")
	assert.NotContains(t, cs.GetConfig().Hub.Services, "loki")
	assert.Contains(t, cs.GetConfig().Spokes[0].Services, "loki")
	assert.NotContains(t, cs.GetConfig().Spokes[0].Services, "cert-manager")
}

func TestLoadAndValidate_MinimalConfigWithDefaults(t *testing.T) {
	// A minimal YAML that only provides required fields and omits all fields
	// that have defaults. After Load() applies defaults, Validate() must pass.
	minimalYAML := fmt.Sprintf(`
clusters:
  - name: minimal-cluster
    dnsName: minimal.example.com
    argocd:
      repo:
        https:
          configs:
            url: "https://github.com/customer/repo.git"
          components:
            url: "https://github.com/managed/repo.git"
    catalogs:
      - %q
    services:
      cert-manager:
        config:
          clusterIssuer:
            email: cert@example.com
`, testGeneralCatalogPath)

	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte(minimalYAML), 0644))

	cs := NewConfigStore(".", configPath, testCatalogLoadOptions())
	require.NoError(t, cs.Load(), "Load should succeed")

	c := cs.GetConfig().Hub
	assert.Equal(t, "dev", c.Stage, "Stage should be defaulted")
	assert.Equal(t, Hub, c.Type, "Type should be derived from hub location")
	assert.Equal(t, "traefik", c.Networking.Ingress.ClassName, "IngressClassName should be defaulted")
	assert.Equal(t, "traefik", c.IngressClassName, "IngressClassName should be defaulted")
}

func TestConfigStore_LoadStripsBootstrapServicesFromV1Alpha4Clusters(t *testing.T) {
	configYAML := fmt.Sprintf(`
version: %s
bootstrapCatalog: %q
clusters:
  - name: migrated-cluster
    stage: dev
    type: hub
    dnsName: migrated.example.com
    ingressClassName: traefik
    catalogs:
      - %q
    argocd:
      repo:
        https:
          configs:
            url: "https://github.com/example/configs.git"
            targetRevision: main
          components:
            url: "https://github.com/example/components.git"
            targetRevision: main
    services:
      argo-cd:
        status: enabled
      bootstrap-crds:
        status: disabled
      cert-manager:
        status: enabled
        config:
          clusterIssuer:
            name: letsencrypt-prod
            email: cert@example.com
            server: https://acme-v02.api.letsencrypt.org/directory
`, "v1alpha4", *testBootstrapCatalogPtr(), testGeneralCatalogPath)

	configPath := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte(configYAML), 0644))

	cs := NewConfigStore(".", configPath, testCatalogLoadOptions())
	require.NoError(t, cs.Load())

	cluster := cs.GetConfig().Hub
	assert.NotContains(t, cluster.Services, "argo-cd")
	assert.NotContains(t, cluster.Services, "bootstrap-crds")
	assert.Contains(t, cluster.Services, "cert-manager")

	require.NoError(t, cs.SaveToFile())

	reloaded := NewConfigStore(".", configPath, testCatalogLoadOptions())
	require.NoError(t, reloaded.Load())
	assert.NotContains(t, reloaded.GetConfig().Hub.Services, "argo-cd")
	assert.NotContains(t, reloaded.GetConfig().Hub.Services, "bootstrap-crds")
	assert.Contains(t, reloaded.GetConfig().Hub.Services, "cert-manager")
}

func TestLoadAndValidate_TerraformProviderNoneDisablesTerraform(t *testing.T) {
	configYAML := fmt.Sprintf(`
version: %s
bootstrapCatalog: %q
clusters:
  - name: helm-only-cluster
    dnsName: helm-only.example.com
    catalogs:
      - %q
    terraform:
      provider: none
    argocd:
      repo:
        https:
          configs:
            url: "https://github.com/customer/repo.git"
          components:
            url: "https://github.com/managed/repo.git"
`, "v1alpha4", *testBootstrapCatalogPtr(), testGeneralCatalogPath)

	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte(configYAML), 0644))

	cs := NewConfigStore(".", configPath, testCatalogLoadOptions())
	require.NoError(t, cs.Load())

	assert.Equal(t, "helm-only-cluster", cs.GetConfig().Hub.Name)
	assert.Nil(t, cs.GetConfig().Hub.Terraform)
}

func TestPlatformSetup_Networking(t *testing.T) {
	for _, tt := range []struct {
		name    string
		field   string
		value   any
		wantErr bool
	}{
		{name: "ingress", field: "networking", value: map[string]any{"type": "ingress", "ingress": map[string]any{"className": "custom"}}},
		{name: "gateway", field: "networking", value: map[string]any{"type": "gateway", "gateway": map[string]any{"name": "edge", "namespace": "networking"}}},
		{name: "invalid type", field: "networking", value: map[string]any{"type": "unknown"}, wantErr: true},
		{name: "legacy field", field: "ingressClassName", value: "custom", wantErr: true},
		{name: "old nested field", field: "networking", value: map[string]any{"ingressClassName": "custom"}, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			instance := configInstance(t, newValidTestConfig())
			hub := instance["hub"].(map[string]any)
			delete(hub, "type")
			hub[tt.field] = tt.value
			document := map[string]any{
				"apiVersion": PlatformSetupAPIVersion,
				"kind":       PlatformSetupKind,
				"metadata":   map[string]any{"name": "platform"},
				"spec":       instance,
			}
			data, err := yaml.Marshal(document)
			require.NoError(t, err)
			_, err = decodePlatformSetup(data)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestConfigStore_LoadRejectsUnknownNetworkingFields(t *testing.T) {
	for _, tt := range []struct {
		name              string
		networking        map[string]any
		serviceNetworking map[string]any
		wantErr           string
	}{
		{name: "old nested ingress class", networking: map[string]any{"type": "ingress", "ingressClassName": "custom"}, wantErr: "ingressClassName"},
		{name: "null old nested ingress class", networking: map[string]any{"ingressClassName": nil}, wantErr: "ingressClassName"},
		{name: "ingress typo", networking: map[string]any{"ingress": map[string]any{"classNam": "custom"}}, wantErr: "classNam"},
		{name: "gateway typo", networking: map[string]any{"type": "gateway", "gateway": map[string]any{"name": "edge", "namespace": "networking", "sectionNam": "https"}}, wantErr: "sectionNam"},
		{name: "service networking typo", serviceNetworking: map[string]any{"annotation": map[string]any{"example.com/key": "value"}}, wantErr: "annotation"},
		{name: "service gateway typo", networking: map[string]any{"type": "gateway", "gateway": map[string]any{"name": "edge", "namespace": "networking"}}, serviceNetworking: map[string]any{"gateway": map[string]any{"name": "edge", "namespace": "networking", "sectionNam": "https"}}, wantErr: "sectionNam"},
		{name: "valid ingress and arbitrary annotations", networking: map[string]any{"type": "ingress", "ingress": map[string]any{"className": "custom"}}, serviceNetworking: map[string]any{"annotations": map[string]any{"example.com/key": "value"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := legacyClustersInstance(t, newValidTestConfig(), ConfigVersionV1Alpha6)
			cluster := raw["clusters"].([]any)[0].(map[string]any)
			if tt.networking != nil {
				cluster["networking"] = tt.networking
			}
			if tt.serviceNetworking != nil {
				svc := cluster["services"].(map[string]any)["cert-manager"].(map[string]any)
				svc["networking"] = tt.serviceNetworking
			}
			data, err := yaml.Marshal(raw)
			require.NoError(t, err)
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			require.NoError(t, os.WriteFile(path, data, 0600))
			store := NewConfigStore(dir, path, catalog.LoadOptions{})
			err = store.Load()
			if tt.wantErr != "" {
				require.ErrorContains(t, err, "decode config")
				require.ErrorContains(t, err, tt.wantErr)
				unchanged, err := os.ReadFile(path)
				require.NoError(t, err)
				assert.Equal(t, data, unchanged)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "custom", store.GetConfig().Hub.Networking.Ingress.ClassName)
			assert.Equal(t, "custom", store.GetConfig().Hub.IngressClassName)
		})
	}
}

func TestConfigStore_LoadValidatesBeforePopulatingCompatibilityFields(t *testing.T) {
	cfg := newValidTestConfig()
	cfg.Hub.DNSName = "not a valid hostname"
	data, err := platformSetupDocument(cfg, "platform")
	require.NoError(t, err)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, data, 0600))
	store := NewConfigStore(dir, path, catalog.LoadOptions{})
	require.ErrorContains(t, store.Load(), "dnsName")
	assert.Empty(t, store.GetConfig().Hub.IngressClassName)
}

func TestConfigStore_LoadRejectsUnknownFields(t *testing.T) {
	for _, scope := range []string{"root", "cluster", "service"} {
		t.Run(scope, func(t *testing.T) {
			raw := legacyClustersInstance(t, newValidTestConfig(), ConfigVersionV1Alpha6)
			target := raw
			if scope != "root" {
				target = raw["clusters"].([]any)[0].(map[string]any)
			}
			if scope == "service" {
				target = target["services"].(map[string]any)["cert-manager"].(map[string]any)
			}
			target["unknownField"] = "value"
			data, err := yaml.Marshal(raw)
			require.NoError(t, err)
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			require.NoError(t, os.WriteFile(path, data, 0600))
			store := NewConfigStore(dir, path, catalog.LoadOptions{})
			require.ErrorContains(t, store.Load(), "invalid keys: unknownField")
		})
	}
}

func TestLoadAndValidate_SpokeWithoutArgoCDSucceedsAndHubWithoutArgoCDFails(t *testing.T) {
	validWithSpokeYAML := fmt.Sprintf(`
version: %s
bootstrapCatalog: %q
clusters:
  - name: hub-cluster
    type: hub
    dnsName: hub.example.com
    catalogs:
      - %q
    argocd:
      repo:
        git:
          configs:
            url: "https://github.com/customer/repo.git"
          components:
            url: "https://github.com/managed/repo.git"
  - name: spoke-cluster
    type: spoke
    dnsName: spoke.example.com
    catalogs:
      - %q
`, ConfigVersionV1Alpha6, *testBootstrapCatalogPtr(), testGeneralCatalogPath, testGeneralCatalogPath)

	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte(validWithSpokeYAML), 0644))

	cs := NewConfigStore(".", configPath, testCatalogLoadOptions())
	require.NoError(t, cs.Load())
	assert.Equal(t, "hub-cluster", cs.GetConfig().Hub.Name)
	assert.Equal(t, Hub, cs.GetConfig().Hub.Type)
	require.NotNil(t, cs.GetConfig().GitOps)
	require.Len(t, cs.GetConfig().Spokes, 1)
	assert.Equal(t, "spoke-cluster", cs.GetConfig().Spokes[0].Name)
	assert.Equal(t, Spoke, cs.GetConfig().Spokes[0].Type)

	invalidHubWithoutArgoCDYAML := fmt.Sprintf(`
version: %s
bootstrapCatalog: %q
clusters:
  - name: hub-cluster
    type: hub
    dnsName: hub.example.com
    catalogs:
      - %q
`, ConfigVersionV1Alpha6, *testBootstrapCatalogPtr(), testGeneralCatalogPath)

	invalidConfigPath := filepath.Join(tempDir, "invalid-config.yaml")
	require.NoError(t, os.WriteFile(invalidConfigPath, []byte(invalidHubWithoutArgoCDYAML), 0644))

	invalidCS := NewConfigStore(".", invalidConfigPath, testCatalogLoadOptions())
	require.Error(t, invalidCS.Load())
}

func TestConfigStore_LoadMigratesV1Alpha6ArgocdToGitOps(t *testing.T) {
	v1alpha6YAML := fmt.Sprintf(`
version: v1alpha6
bootstrapCatalog: %q
clusters:
  - name: test-hub
    type: hub
    stage: dev
    dnsName: hub.example.com
    catalogs:
      - %q
    argocd:
      selfManaged: enabled
      repo:
        git:
          configs:
            url: "https://github.com/example/configs.git"
            targetRevision: main
          components:
            url: "https://github.com/example/components.git"
            targetRevision: main
      helmRepo:
        url: "https://charts.example.com"
    services:
      cert-manager:
        status: enabled
`, *testBootstrapCatalogPtr(), testGeneralCatalogPath)

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(v1alpha6YAML), 0600))

	store := NewConfigStore(dir, path, testCatalogLoadOptions())
	require.NoError(t, store.Load())

	cfg := store.GetConfig()
	require.NotNil(t, cfg.GitOps)
	assert.Equal(t, GitOpsEngineArgoCD, cfg.GitOps.Engine)
	assert.Equal(t, ArgoCDSelfManagedEnabled, cfg.GitOps.SelfManaged)
	assert.Equal(t, "https://github.com/example/configs.git", cfg.GitOps.Repo.Git.Configs.URL)
	assert.Equal(t, "https://github.com/example/components.git", cfg.GitOps.Repo.Git.Components.URL)
	require.NotNil(t, cfg.GitOps.HelmRepo)
	assert.Equal(t, "https://charts.example.com", cfg.GitOps.HelmRepo.URL)

	// Hub has derived Type populated in memory
	assert.Equal(t, "test-hub", cfg.Hub.Name)
	assert.Equal(t, Hub, cfg.Hub.Type)
	assert.Empty(t, cfg.Spokes)
	assert.Equal(t, &PlatformConfig{
		DefaultImagePullSecrets: &DefaultImagePullSecrets{
			Enabled: true,
			Secrets: []ImagePullSecretReference{{Name: DefaultImagePullSecretName}},
		},
	}, cfg.Config)

	// When persisted, it is written as PlatformSetup with top-level gitops and hub, without clusters, type, or cluster.argocd
	saved, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(saved), "clusters:")
	assert.NotContains(t, string(saved), "argocd:")

	var rawDoc map[string]any
	require.NoError(t, yaml.Unmarshal(saved, &rawDoc))
	assert.Equal(t, PlatformSetupAPIVersion, rawDoc["apiVersion"])
	assert.Equal(t, PlatformSetupKind, rawDoc["kind"])
	spec := rawDoc["spec"].(map[string]any)
	assert.Contains(t, spec, "gitops")
	assert.Contains(t, spec, "hub")
	assert.NotContains(t, spec, "defaultImagePullSecrets")
	assert.Equal(t, map[string]any{
		"defaultImagePullSecrets": map[string]any{
			"enabled": true,
			"secrets": []any{
				map[string]any{"name": DefaultImagePullSecretName},
			},
		},
	}, spec["config"])
	assert.NotContains(t, spec, "clusters")
	hubMap := spec["hub"].(map[string]any)
	assert.NotContains(t, hubMap, "type")
	assert.NotContains(t, hubMap, "argocd")
}

func TestConfigStore_RejectsPlatformSetupWithClusterArgoCD(t *testing.T) {
	manualPlatformSetup := fmt.Sprintf(`
apiVersion: %s
kind: %s
metadata:
  name: platform
spec:
  bootstrapCatalog: %q
  gitops:
    engine: argocd
    selfManaged: enabled
    repo:
      git:
        configs:
          url: "https://github.com/example/configs.git"
          targetRevision: main
        components:
          url: "https://github.com/example/components.git"
          targetRevision: main
  hub:
    name: manual-cluster
    stage: dev
    dnsName: manual.example.com
    catalogs:
      - %q
    argocd:
      selfManaged: enabled
      repo:
        git:
          configs:
            url: "https://github.com/example/configs.git"
            targetRevision: main
          components:
            url: "https://github.com/example/components.git"
            targetRevision: main
    services:
      cert-manager:
        status: enabled
`, PlatformSetupAPIVersion, PlatformSetupKind, *testBootstrapCatalogPtr(), testGeneralCatalogPath)

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(manualPlatformSetup), 0600))

	store := NewConfigStore(dir, path, testCatalogLoadOptions())
	err := store.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "field is not declared by the CRD schema")
}

func TestConfigStore_RejectsPlatformSetupWithoutGitOps(t *testing.T) {
	noGitOpsYAML := fmt.Sprintf(`
apiVersion: %s
kind: %s
metadata:
  name: platform
spec:
  bootstrapCatalog: %q
  hub:
    name: test-hub
    stage: dev
    dnsName: hub.example.com
    catalogs:
      - %q
    services:
      cert-manager:
        status: enabled
`, PlatformSetupAPIVersion, PlatformSetupKind, *testBootstrapCatalogPtr(), testGeneralCatalogPath)

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(noGitOpsYAML), 0600))

	store := NewConfigStore(dir, path, testCatalogLoadOptions())
	err := store.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "spec.gitops: Required value")
}

func TestConfigStore_RejectsPlatformSetupWithTypeFieldOrClustersKey(t *testing.T) {
	tests := []struct {
		name        string
		yamlContent string
		wantErr     string
	}{
		{
			name: "hub with explicit type field",
			yamlContent: fmt.Sprintf(`
apiVersion: %s
kind: %s
metadata:
  name: platform
spec:
  bootstrapCatalog: %q
  gitops:
    engine: argocd
    repo:
      git:
        configs:
          url: "https://github.com/example/configs.git"
        components:
          url: "https://github.com/example/components.git"
  hub:
    name: test-hub
    type: hub
    dnsName: hub.example.com
    catalogs:
      - %q
    services:
      cert-manager:
        status: enabled
`, PlatformSetupAPIVersion, PlatformSetupKind, *testBootstrapCatalogPtr(), testGeneralCatalogPath),
			wantErr: "field is not declared by the CRD schema",
		},
		{
			name: "hub with gitopsOverrides",
			yamlContent: fmt.Sprintf(`
apiVersion: %s
kind: %s
metadata:
  name: platform
spec:
  bootstrapCatalog: %q
  gitops:
    engine: argocd
    repo:
      git:
        configs:
          url: "https://github.com/example/configs.git"
        components:
          url: "https://github.com/example/components.git"
  hub:
    name: test-hub
    dnsName: hub.example.com
    gitopsOverrides:
      targetRevision: staging
    catalogs:
      - %q
    services:
      cert-manager:
        status: enabled
`, PlatformSetupAPIVersion, PlatformSetupKind, *testBootstrapCatalogPtr(), testGeneralCatalogPath),
			wantErr: "field is not declared by the CRD schema",
		},
		{
			name: "legacy clusters field in PlatformSetup",
			yamlContent: fmt.Sprintf(`
apiVersion: %s
kind: %s
metadata:
  name: platform
spec:
  bootstrapCatalog: %q
  gitops:
    engine: argocd
    repo:
      git:
        configs:
          url: "https://github.com/example/configs.git"
        components:
          url: "https://github.com/example/components.git"
  clusters:
    - name: test-hub
      dnsName: hub.example.com
      services: {}
`, PlatformSetupAPIVersion, PlatformSetupKind, *testBootstrapCatalogPtr()),
			wantErr: "field is not declared by the CRD schema",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			require.NoError(t, os.WriteFile(path, []byte(tt.yamlContent), 0600))

			store := NewConfigStore(dir, path, testCatalogLoadOptions())
			err := store.Load()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestConfigStore_DynamicJSONSchemaForHubAndSpokes(t *testing.T) {
	cfg := newValidTestConfig()
	cfg.Hub.Catalogs = []string{testGeneralCatalogPath}
	spoke := SpokeCluster{
		Cluster: cfg.Hub,
		GitOpsOverrides: &GitOpsOverrides{
			TargetRevision: "staging",
		},
	}
	spoke.Name = "spoke-logging"
	spoke.DNSName = "spoke-logging.example.com"
	spoke.Catalogs = []string{testCustomCatalogPath}
	spoke.Services = service.Services{}
	cfg.Spokes = []SpokeCluster{spoke}

	cs := createLoadedConfigStore(t, cfg)
	schema, err := cs.DynamicJSONSchema()
	require.NoError(t, err)

	specProps := schema["properties"].(map[string]any)["spec"].(map[string]any)["properties"].(map[string]any)
	assert.Contains(t, specProps, "config")
	assert.NotContains(t, specProps, "defaultImagePullSecrets")
	specConfigProps := specProps["config"].(map[string]any)["properties"].(map[string]any)
	assert.Contains(t, specConfigProps, "defaultImagePullSecrets")
	hubProps := specProps["hub"].(map[string]any)["properties"].(map[string]any)
	assert.Contains(t, hubProps, "config")
	assert.NotContains(t, hubProps, "imagePullSecrets")
	hubConfigProps := hubProps["config"].(map[string]any)["properties"].(map[string]any)
	assert.Contains(t, hubConfigProps, "imagePullSecrets")
	hubServices := hubProps["services"].(map[string]any)["properties"].(map[string]any)
	assert.Contains(t, hubServices, "cert-manager")
	assert.NotContains(t, hubServices, "loki")

	spokesItems := specProps["spokes"].(map[string]any)["items"].(map[string]any)
	branches := spokesItems["oneOf"].([]any)
	require.Len(t, branches, 1)
	spokeProps := branches[0].(map[string]any)["properties"].(map[string]any)
	assert.Contains(t, spokeProps, "config")
	assert.NotContains(t, spokeProps, "imagePullSecrets")
	spokeConfigProps := spokeProps["config"].(map[string]any)["properties"].(map[string]any)
	assert.Contains(t, spokeConfigProps, "imagePullSecrets")
	assert.Equal(t, "spoke-logging", spokeProps["name"].(map[string]any)["const"])
	spokeServices := spokeProps["services"].(map[string]any)["properties"].(map[string]any)
	assert.Contains(t, spokeServices, "loki")
	assert.NotContains(t, spokeServices, "cert-manager")
}
