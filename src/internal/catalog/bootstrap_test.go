package catalog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBootstrapServiceForEngine(t *testing.T) {
	tests := []struct {
		name    string
		engine  string
		want    string
		wantErr string
	}{
		{
			name:   "empty defaults to argo-cd",
			engine: "",
			want:   BootstrapServiceArgoCD,
		},
		{
			name:   "argocd maps to argo-cd",
			engine: "argocd",
			want:   BootstrapServiceArgoCD,
		},
		{
			name:   "flux maps to flux",
			engine: "flux",
			want:   BootstrapServiceFlux,
		},
		{
			name:    "unsupported engine returns error",
			engine:  "sveltos",
			wantErr: `unsupported GitOps engine "sveltos"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := BootstrapServiceForEngine(tt.engine)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestIsBootstrapAndGitOpsEngineService(t *testing.T) {
	assert.True(t, IsBootstrapService(BootstrapServiceArgoCD))
	assert.True(t, IsBootstrapService(BootstrapServiceFlux))
	assert.True(t, IsBootstrapService(BootstrapServiceCRDs))
	assert.True(t, IsBootstrapService(BootstrapServiceClusterCredentialRotator))
	assert.False(t, IsBootstrapService("cert-manager"))

	assert.True(t, IsGitOpsEngineBootstrapService(BootstrapServiceArgoCD))
	assert.True(t, IsGitOpsEngineBootstrapService(BootstrapServiceFlux))
	assert.False(t, IsGitOpsEngineBootstrapService(BootstrapServiceCRDs))
	assert.False(t, IsGitOpsEngineBootstrapService(BootstrapServiceClusterCredentialRotator))
	assert.False(t, IsGitOpsEngineBootstrapService("cert-manager"))
}

func TestUserConfigurableServices_ExcludesFluxAndBootstrapServices(t *testing.T) {
	cat := Catalog{
		Services: map[string]ServiceDefinition{
			BootstrapServiceArgoCD:                   {Metadata: Metadata{Name: BootstrapServiceArgoCD}},
			BootstrapServiceFlux:                     {Metadata: Metadata{Name: BootstrapServiceFlux}},
			BootstrapServiceCRDs:                     {Metadata: Metadata{Name: BootstrapServiceCRDs}},
			BootstrapServiceClusterCredentialRotator: {Metadata: Metadata{Name: BootstrapServiceClusterCredentialRotator}},
			"cert-manager":                           {Metadata: Metadata{Name: "cert-manager"}},
			"headlamp":                               {Metadata: Metadata{Name: "headlamp"}},
		},
	}

	filtered := cat.UserConfigurableServices()
	assert.Contains(t, filtered.Services, "cert-manager")
	assert.Contains(t, filtered.Services, "headlamp")
	assert.NotContains(t, filtered.Services, BootstrapServiceArgoCD)
	assert.NotContains(t, filtered.Services, BootstrapServiceFlux)
	assert.NotContains(t, filtered.Services, BootstrapServiceCRDs)
	assert.NotContains(t, filtered.Services, BootstrapServiceClusterCredentialRotator)
}
