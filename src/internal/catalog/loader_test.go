package catalog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kubara-io/kubara/internal/service"
	internaltestutil "github.com/kubara-io/kubara/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createCatalogFixturePaths(t *testing.T) (string, string) {
	t.Helper()

	bootstrapPath, generalPath, err := internaltestutil.CreateCatalogFixtures(filepath.Join(t.TempDir(), "catalogs"))
	require.NoError(t, err)

	return bootstrapPath, generalPath
}

func TestLoad_UsesBootstrapCatalogByDefault(t *testing.T) {
	bootstrapPath, _ := createCatalogFixturePaths(t)

	cat, err := Load(LoadOptions{BootstrapCatalog: bootstrapPath})
	require.NoError(t, err)

	assert.Contains(t, cat.Services, "argo-cd")
	assert.Contains(t, cat.Services, "bootstrap-crds")
}

func TestLoad_MergesGeneralCatalogAfterBootstrap(t *testing.T) {
	bootstrapPath, generalPath := createCatalogFixturePaths(t)

	cat, err := Load(LoadOptions{
		BootstrapCatalog: bootstrapPath,
		Catalogs:         []string{generalPath},
	})
	require.NoError(t, err)

	assert.Contains(t, cat.Services, "argo-cd")
	assert.Contains(t, cat.Services, "bootstrap-crds")
	assert.Contains(t, cat.Services, "cert-manager")
}

func TestResolveLoadOptions_PreservesPortableReferences(t *testing.T) {
	options, err := ResolveLoadOptions("/workspace", "", []string{"./catalog", DefaultGeneralCatalog}, true)
	require.NoError(t, err)

	assert.Equal(t, "/workspace", options.CWD)
	assert.Equal(t, []string{"./catalog", DefaultGeneralCatalog}, options.Catalogs)
	assert.True(t, options.Overwrite)
}

func TestResolveLoadOptionsWithBootstrap_PreservesPortableReferences(t *testing.T) {
	options, err := ResolveLoadOptions(
		"/workspace",
		"./bootstrap",
		[]string{"./catalog", DefaultGeneralCatalog},
		true,
	)
	require.NoError(t, err)

	assert.Equal(t, "/workspace", options.CWD)
	assert.Equal(t, "./bootstrap", options.BootstrapCatalog)
	assert.Equal(t, []string{"./catalog", DefaultGeneralCatalog}, options.Catalogs)
	assert.True(t, options.Overwrite)
}

func TestCatalogManifest_Validate_APIVersionCompatibility(t *testing.T) {
	tests := []struct {
		name       string
		apiVersion string
		wantErr    string
	}{
		{
			name:       "supported apiVersion",
			apiVersion: "kubara.io/v1alpha1",
		},
		{
			name:       "supported apiVersion with surrounding whitespace",
			apiVersion: "  kubara.io/v1alpha1\n",
		},
		{
			name:       "unsupported older apiVersion",
			apiVersion: "kubara.io/v1alpha0",
			wantErr:    `unsupported apiVersion "kubara.io/v1alpha0" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`,
		},
		{
			name:       "unsupported newer alpha apiVersion",
			apiVersion: "kubara.io/v1alpha2",
			wantErr:    `unsupported apiVersion "kubara.io/v1alpha2" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`,
		},
		{
			name:       "unsupported newer beta apiVersion",
			apiVersion: "kubara.io/v1beta1",
			wantErr:    `unsupported apiVersion "kubara.io/v1beta1" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`,
		},
		{
			name:       "unsupported newer stable apiVersion",
			apiVersion: "kubara.io/v1",
			wantErr:    `unsupported apiVersion "kubara.io/v1" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`,
		},
		{
			name:       "unknown group apiVersion",
			apiVersion: "example.io/v1alpha1",
			wantErr:    `unsupported apiVersion "example.io/v1alpha1" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`,
		},
		{
			name:       "malformed apiVersion",
			apiVersion: "v1alpha1",
			wantErr:    `unsupported apiVersion "v1alpha1" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`,
		},
		{
			name:       "missing apiVersion",
			apiVersion: "",
			wantErr:    "missing apiVersion",
		},
		{
			name:       "whitespace-only apiVersion",
			apiVersion: "   ",
			wantErr:    "missing apiVersion",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manifest := CatalogManifest{
				APIVersion: tt.apiVersion,
				Kind:       CatalogKind,
				Metadata:   Metadata{Name: "example-catalog"},
				Spec:       CatalogSpec{Version: "1.0.0"},
			}

			err := manifest.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tt.wantErr)
		})
	}
}

func TestServiceDefinition_Validate_APIVersionCompatibility(t *testing.T) {
	tests := []struct {
		name       string
		apiVersion string
		wantErr    string
	}{
		{
			name:       "supported apiVersion",
			apiVersion: "kubara.io/v1alpha1",
		},
		{
			name:       "supported apiVersion with surrounding whitespace",
			apiVersion: "\tkubara.io/v1alpha1 ",
		},
		{
			name:       "unsupported older apiVersion",
			apiVersion: "kubara.io/v1alpha0",
			wantErr:    `unsupported apiVersion "kubara.io/v1alpha0" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`,
		},
		{
			name:       "unsupported newer apiVersion",
			apiVersion: "kubara.io/v1alpha2",
			wantErr:    `unsupported apiVersion "kubara.io/v1alpha2" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`,
		},
		{
			name:       "unknown apiVersion",
			apiVersion: "custom.io/v1",
			wantErr:    `unsupported apiVersion "custom.io/v1" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`,
		},
		{
			name:       "malformed apiVersion",
			apiVersion: "kubara.io/",
			wantErr:    `unsupported apiVersion "kubara.io/" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`,
		},
		{
			name:       "missing apiVersion",
			apiVersion: "",
			wantErr:    "missing apiVersion",
		},
		{
			name:       "whitespace-only apiVersion",
			apiVersion: "  \t ",
			wantErr:    "missing apiVersion",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			def := ServiceDefinition{
				APIVersion: tt.apiVersion,
				Kind:       ServiceDefinitionKind,
				Metadata:   Metadata{Name: "demo-service"},
				Spec: ServiceSpec{
					ChartPath: "demo-service",
					Status:    service.StatusEnabled,
				},
			}

			err := def.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tt.wantErr)
		})
	}
}

func TestLoadCatalogManifest_UnsupportedAPIVersionWithIncompatibleSpec(t *testing.T) {
	catalogRoot := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(catalogRoot, "Catalog.yaml"), []byte(`apiVersion: kubara.io/v1alpha2
kind: Catalog
metadata:
  name: future-catalog
spec:
  version:
    major: 2
    minor: 0
`), 0o600))

	_, err := LoadCatalogManifest(catalogRoot)
	require.EqualError(
		t,
		err,
		`invalid Catalog.yaml: unsupported apiVersion "kubara.io/v1alpha2" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`,
	)
}

func TestSupportedAPIVersionWithInvalidSpecPreservesUnmarshalError(t *testing.T) {
	t.Run("catalog manifest", func(t *testing.T) {
		catalogRoot := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(catalogRoot, "Catalog.yaml"), []byte(`apiVersion: kubara.io/v1alpha1
kind: Catalog
metadata:
  name: broken-catalog
spec:
  version:
    major: 1
    minor: 0
`), 0o600))

		_, err := LoadCatalogManifest(catalogRoot)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unmarshal")
		assert.NotContains(t, err.Error(), "unsupported apiVersion")
	})

	t.Run("service definition", func(t *testing.T) {
		bootstrapPath, generalPath := createCatalogFixturePaths(t)
		require.NoError(t, os.WriteFile(filepath.Join(generalPath, "services", "cert-manager.yaml"), []byte(`apiVersion: kubara.io/v1alpha1
kind: ServiceDefinition
metadata:
  name: cert-manager
spec:
  chartPath:
    repository: oci://registry.example.com/charts
    name: cert-manager
  status: enabled
`), 0o600))

		_, err := Load(LoadOptions{
			BootstrapCatalog: bootstrapPath,
			Catalogs:         []string{generalPath},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), `unmarshal "cert-manager.yaml"`)
		assert.NotContains(t, err.Error(), "unsupported apiVersion")
	})
}

func TestLoad_RejectsIncompatibleCatalogAndServiceDefinitions(t *testing.T) {
	t.Run("incompatible local catalog manifest", func(t *testing.T) {
		bootstrapPath, generalPath := createCatalogFixturePaths(t)
		require.NoError(t, os.WriteFile(filepath.Join(generalPath, "Catalog.yaml"), []byte(`apiVersion: kubara.io/v1alpha2
kind: Catalog
metadata:
  name: general
spec:
  version: 1.0.0
`), 0o600))

		_, err := Load(LoadOptions{
			BootstrapCatalog: bootstrapPath,
			Catalogs:         []string{generalPath},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), `invalid Catalog.yaml: unsupported apiVersion "kubara.io/v1alpha2" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`)
	})

	t.Run("incompatible service definition", func(t *testing.T) {
		bootstrapPath, generalPath := createCatalogFixturePaths(t)
		require.NoError(t, os.WriteFile(filepath.Join(generalPath, "services", "cert-manager.yaml"), []byte(`apiVersion: kubara.io/v1alpha2
kind: ServiceDefinition
metadata:
  name: cert-manager
spec:
  chartPath: cert-manager
  status: enabled
`), 0o600))

		_, err := Load(LoadOptions{
			BootstrapCatalog: bootstrapPath,
			Catalogs:         []string{generalPath},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), `invalid service definition "cert-manager.yaml": unsupported apiVersion "kubara.io/v1alpha2" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`)
	})

	t.Run("incompatible service definition with structurally incompatible spec", func(t *testing.T) {
		bootstrapPath, generalPath := createCatalogFixturePaths(t)
		require.NoError(t, os.WriteFile(filepath.Join(generalPath, "services", "cert-manager.yaml"), []byte(`apiVersion: kubara.io/v1alpha2
kind: ServiceDefinition
metadata:
  name: cert-manager
spec:
  chartPath:
    repository: oci://registry.example.com/charts
    name: cert-manager
  status:
    default: enabled
`), 0o600))

		_, err := Load(LoadOptions{
			BootstrapCatalog: bootstrapPath,
			Catalogs:         []string{generalPath},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), `invalid service definition "cert-manager.yaml": unsupported apiVersion "kubara.io/v1alpha2" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`)
	})

	t.Run("incompatible cached OCI catalog rejected on consumption while unpackage remains available", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		bootstrapPath, _ := createCatalogFixturePaths(t)

		catalogRoot := filepath.Join(t.TempDir(), "demo-catalog")
		writeCatalogFixture(t, catalogRoot, "demo-catalog", "1.2.3")
		packaged, err := PackageCatalog(PackageOptions{CatalogRoot: catalogRoot})
		require.NoError(t, err)

		cachedManifestPath := filepath.Join(artifactRootPath(packaged.Artifact), "Catalog.yaml")
		require.NoError(t, os.WriteFile(cachedManifestPath, []byte(`apiVersion: kubara.io/v1alpha2
kind: Catalog
metadata:
  name: demo-catalog
spec:
  version: 1.2.3
`), 0o600))

		_, err = Load(LoadOptions{
			BootstrapCatalog: bootstrapPath,
			Catalogs:         []string{packaged.Reference},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), `invalid Catalog.yaml: unsupported apiVersion "kubara.io/v1alpha2" (supported versions: kubara.io/v1alpha1); please use a compatible catalog or a kubara CLI version that supports this API version`)

		unpackResult, err := UnpackageCatalog(UnpackageOptions{
			Reference: packaged.Reference,
			WorkDir:   t.TempDir(),
		})
		require.NoError(t, err)
		assert.FileExists(t, filepath.Join(unpackResult.OutputPath, "Catalog.yaml"))
	})
}

func TestLoad_SupportsLocalCatalogWithoutCatalogManifest(t *testing.T) {
	bootstrapPath, _ := createCatalogFixturePaths(t)
	legacyCatalogDir := filepath.Join(t.TempDir(), "legacy-catalog")
	require.NoError(t, os.MkdirAll(filepath.Join(legacyCatalogDir, "services"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(legacyCatalogDir, "services", "custom-service.yaml"), []byte(`apiVersion: kubara.io/v1alpha1
kind: ServiceDefinition
metadata:
  name: custom-service
spec:
  chartPath: custom-service
  status: enabled
`), 0o600))

	cat, err := Load(LoadOptions{
		BootstrapCatalog: bootstrapPath,
		Catalogs:         []string{legacyCatalogDir},
	})
	require.NoError(t, err)
	assert.Contains(t, cat.Services, "custom-service")
}
