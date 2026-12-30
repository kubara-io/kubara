package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/kubara-io/kubara/internal/catalog"
	"github.com/kubara-io/kubara/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v1 "k8s.io/api/core/v1"
)

const completionMessageTemplate = `
🎉 ArgoCD bootstrap complete!

You can access the Argo CD UI with user "wizard" and your chosen password "%s" at:

    kubectl port-forward svc/argocd-server -n argocd 8080:443 --kubeconfig ...

Then open: http://localhost:8080/argocd%s

📝 Next steps:
1. Log in with username: wizard
2. Configure your applications
3. Set up monitoring and logging as needed`

func Test_UsesClusterDNSNameForIngressURL(t *testing.T) {
	config := CompletionLogConfig{}
	config.WizardPassword = "wizard_password"
	config.ClusterDNSName = "cluster.example.com"

	expected := fmt.Sprintf(completionMessageTemplate, config.WizardPassword,
		" or try: https://cluster.example.com/argocd (if ingress is running)")
	actual := CreateCompletionMessage(config)
	assert.Equal(t, expected, actual)
}

func Test_MissingEnvVariableLeadsToURLBeingOmitted(t *testing.T) {
	config := CompletionLogConfig{}

	config.WizardPassword = "wizard_password"

	expected := fmt.Sprintf(completionMessageTemplate, config.WizardPassword, "")
	actual := CreateCompletionMessage(config)

	assert.Equal(t, expected, actual)
}

func TestLocalCompletionMessageUsesWizardLoginOnly(t *testing.T) {
	config := CompletionLogConfig{
		Local:          true,
		ClusterDNSName: "127.0.0.1.traefik.me",
		WizardPassword: "magic",
		OpenBaoHost:    "openbao.127.0.0.1.traefik.me",
	}

	actual := CreateCompletionMessage(config)

	assert.Contains(t, actual, "wizard / magic")
	assert.NotContains(t, actual, "OpenBao-backed SSO via Dex")
	assert.Contains(t, actual, "https://openbao.127.0.0.1.traefik.me/ui")
	assert.NotContains(t, actual, "login with root")
	assert.Contains(t, actual, "Retrieve the generated local OpenBao root token")
}

func TestFluxCompletionMessage(t *testing.T) {
	t.Run("with headlamp disabled shows tip instead of headlamp commands", func(t *testing.T) {
		actual := CreateCompletionMessage(CompletionLogConfig{
			Engine:          config.GitOpsEngineFlux,
			ClusterDNSName:  "hub.example.com",
			HeadlampEnabled: false,
		})

		assert.Contains(t, actual, "Flux bootstrap complete!")
		assert.Contains(t, actual, "flux-system")
		assert.Contains(t, actual, "Tip: Flux has no built-in UI. Set `services.headlamp.status: enabled` in config.yaml (and re-run `kubara generate --helm`) to deploy Headlamp with the Flux plugin.")
		assert.NotContains(t, actual, "headlamp-viewer")
		assert.NotContains(t, actual, "headlamp-admin")
		assert.NotContains(t, actual, "port-forward svc/headlamp")
		assert.NotContains(t, actual, "Argo CD")
	})

	t.Run("with headlamp enabled shows UI and token commands", func(t *testing.T) {
		actual := CreateCompletionMessage(CompletionLogConfig{
			Engine:          config.GitOpsEngineFlux,
			ClusterDNSName:  "hub.example.com",
			HeadlampEnabled: true,
		})

		assert.Contains(t, actual, "Flux bootstrap complete!")
		assert.Contains(t, actual, "flux-system")
		assert.Contains(t, actual, "https://flux.hub.example.com")
		assert.Contains(t, actual, "headlamp-viewer")
		assert.Contains(t, actual, "headlamp-admin")
		assert.NotContains(t, actual, "Tip: Flux has no built-in UI.")
		assert.NotContains(t, actual, "Argo CD")
	})
}

func TestLocalFluxCompletionMessage(t *testing.T) {
	t.Run("with headlamp disabled omits Flux UI link and shows tip", func(t *testing.T) {
		actual := CreateCompletionMessage(CompletionLogConfig{
			Engine:          config.GitOpsEngineFlux,
			Local:           true,
			ClusterDNSName:  "127.0.0.1.traefik.me",
			WizardPassword:  "magic",
			OpenBaoHost:     "openbao.127.0.0.1.traefik.me",
			HeadlampEnabled: false,
		})

		assert.Contains(t, actual, "Local kubara Flux bootstrap complete!")
		assert.Contains(t, actual, "flux-system")
		assert.Contains(t, actual, "wizard / magic")
		assert.Contains(t, actual, "https://openbao.127.0.0.1.traefik.me/ui")
		assert.Contains(t, actual, "Tip: Flux has no built-in UI. Set `services.headlamp.status: enabled` in config.yaml (and re-run `kubara generate --helm`) to deploy Headlamp with the Flux plugin.")
		assert.NotContains(t, actual, "https://flux.127.0.0.1.traefik.me")
		assert.NotContains(t, actual, "headlamp-viewer")
		assert.NotContains(t, actual, "headlamp-admin")
		assert.NotContains(t, actual, "argocd-server")
	})

	t.Run("with headlamp enabled shows Flux UI link and token commands", func(t *testing.T) {
		actual := CreateCompletionMessage(CompletionLogConfig{
			Engine:          config.GitOpsEngineFlux,
			Local:           true,
			ClusterDNSName:  "127.0.0.1.traefik.me",
			WizardPassword:  "magic",
			OpenBaoHost:     "openbao.127.0.0.1.traefik.me",
			HeadlampEnabled: true,
		})

		assert.Contains(t, actual, "Local kubara Flux bootstrap complete!")
		assert.Contains(t, actual, "flux-system")
		assert.Contains(t, actual, "wizard / magic")
		assert.Contains(t, actual, "https://flux.127.0.0.1.traefik.me")
		assert.Contains(t, actual, "headlamp-viewer")
		assert.Contains(t, actual, "headlamp-admin")
		assert.Contains(t, actual, "https://openbao.127.0.0.1.traefik.me/ui")
		assert.NotContains(t, actual, "Tip: Flux has no built-in UI.")
		assert.NotContains(t, actual, "argocd-server")
	})
}

func TestBuildLocalTraefikBootstrapServiceMatchesHelmOwnershipMetadata(t *testing.T) {
	service := buildLocalTraefikBootstrapService()

	assert.Equal(t, localTraefikReleaseName, service.Name)
	assert.Equal(t, localTraefikNamespace, service.Namespace)
	assert.Equal(t, v1.ServiceTypeLoadBalancer, service.Spec.Type)
	assert.Equal(t, "Helm", service.Labels["app.kubernetes.io/managed-by"])
	assert.Equal(t, "traefik-traefik", service.Labels["app.kubernetes.io/instance"])
	assert.Equal(t, localTraefikReleaseName, service.Annotations["meta.helm.sh/release-name"])
	assert.Equal(t, localTraefikNamespace, service.Annotations["meta.helm.sh/release-namespace"])
}

func TestOverlayValuesForChartIncludesGeneratedValuesYaml(t *testing.T) {
	tempDir := t.TempDir()
	opts := &Options{
		PlatformConfigs: tempDir,
		ClusterName:     "test-cluster",
	}

	valuesPaths := overlayValuesForChart(opts, "argo-cd")

	assert.Equal(t, []string{
		filepath.Join(tempDir, "test-cluster", "helm", "argo-cd", "values.generated.yaml"),
	}, valuesPaths)
}

func TestOverlayValuesForChartIncludesExtraValuesFilesInLexicalOrder(t *testing.T) {
	// Include glob metacharacters in parent directory to verify ReadDir avoids filepath.Glob pitfalls.
	tempDir := filepath.Join(t.TempDir(), "work[1]")
	chartDir := filepath.Join(tempDir, "test-cluster", "helm", "argo-cd")
	require.NoError(t, os.MkdirAll(chartDir, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(chartDir, "values-dir.yaml"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "additional-values.yaml"), []byte("legacy: true\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "values-z.yaml"), []byte("z: true\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "values-additional.yaml"), []byte("argo-cd: {}\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "values-a.yaml"), []byte("a: true\n"), 0o644))

	opts := &Options{
		PlatformConfigs: tempDir,
		ClusterName:     "test-cluster",
	}

	valuesPaths := overlayValuesForChart(opts, "argo-cd")

	assert.Equal(t, []string{
		filepath.Join(chartDir, "values.generated.yaml"),
		filepath.Join(chartDir, "values-a.yaml"),
		filepath.Join(chartDir, "values-additional.yaml"),
		filepath.Join(chartDir, "values-z.yaml"),
	}, valuesPaths)
}

func TestWriteLocalCertManagerValues(t *testing.T) {
	t.Run("argocd omits helm hook annotations", func(t *testing.T) {
		valuesPath := filepath.Join(t.TempDir(), "values-additional.yaml")
		require.NoError(t, writeLocalCertManagerValues(&LocalState{CertManagerValuesPath: valuesPath}, config.GitOpsEngineArgoCD))
		content, err := os.ReadFile(valuesPath)
		require.NoError(t, err)
		assert.Contains(t, string(content), "name: selfsigned-root-issuer")
		assert.NotContains(t, string(content), "helm.sh/hook")
	})

	t.Run("flux includes helm hook annotations for webhook readiness", func(t *testing.T) {
		valuesPath := filepath.Join(t.TempDir(), "values-additional.yaml")
		require.NoError(t, writeLocalCertManagerValues(&LocalState{CertManagerValuesPath: valuesPath}, config.GitOpsEngineFlux))
		content, err := os.ReadFile(valuesPath)
		require.NoError(t, err)
		assert.Contains(t, string(content), "name: selfsigned-root-issuer")
		assert.Contains(t, string(content), "helm.sh/hook: post-install,post-upgrade")
	})
}

func TestWriteLocalFluxValuesMountsHostCACertificates(t *testing.T) {
	valuesPath := filepath.Join(t.TempDir(), "values-additional.yaml")
	require.NoError(t, writeLocalFluxValues(&LocalState{FluxValuesPath: valuesPath}))

	content, err := os.ReadFile(valuesPath)
	require.NoError(t, err)
	assert.Contains(t, string(content), "flux2:")
	assert.Contains(t, string(content), "sourceController:")
	assert.Contains(t, string(content), "mountPath: "+localKindHostCACertPath)
	assert.Contains(t, string(content), "path: "+localKindHostCACertPath)
}

func TestAddHelmRepositories_SkipsOCIAndEmptyDependencies(t *testing.T) {
	// Empty PATH guarantees any attempt to invoke `helm repo add` or `helm repo update` fails.
	t.Setenv("PATH", t.TempDir())

	chartDir := filepath.Join(t.TempDir(), "flux")
	require.NoError(t, os.MkdirAll(chartDir, 0o750))
	chartYAML := `apiVersion: v2
name: flux
version: 0.1.0
dependencies:
  - name: flux2
    version: "2.20.0"
    repository: oci://ghcr.io/fluxcd-community/charts
`
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "Chart.yaml"), []byte(chartYAML), 0o600))

	err := addHelmRepositories(context.Background(), []BootstrapChart{
		{Name: "flux", Path: chartDir, Enabled: true},
	})
	require.NoError(t, err)
}

func TestLocalOpenBaoExecArgsPreservesSecretValues(t *testing.T) {
	args := localOpenBaoExecArgs("root-token", false,
		"bao", "kv", "put", "kv/example",
		"password=review$UNSET",
		"command=$(id)",
		"multiline=first\nsecond",
	)

	assert.Equal(t, []string{
		"-n", localOpenBaoNamespace,
		"exec",
		localOpenBaoPodName,
		"-c", "openbao",
		"--",
		"env", "BAO_TOKEN=root-token",
		"bao", "kv", "put", "kv/example",
		"password=review$UNSET",
		"command=$(id)",
		"multiline=first\nsecond",
	}, args)
	assert.NotContains(t, args, "sh")
}

func TestRedactOpenBaoToken(t *testing.T) {
	commandErr := errors.New("env BAO_TOKEN=root-token bao kv put failed: root-token")
	err := fmt.Errorf("execute local OpenBao command: %w", &redactedOpenBaoCommandError{
		err:   commandErr,
		token: "root-token",
	})

	assert.Equal(t, "execute local OpenBao command: env BAO_TOKEN=<redacted> bao kv put failed: <redacted>", err.Error())
	assert.ErrorIs(t, err, commandErr)
}

func TestWriteLocalOpenBaoValuesUsesChartServerImageForAutoUnsealer(t *testing.T) {
	valuesPath := filepath.Join(t.TempDir(), "values.yaml")
	state := &LocalState{
		OpenBaoValuesPath: valuesPath,
		OpenBaoHost:       "openbao.127.0.0.1.traefik.me",
	}

	require.NoError(t, writeLocalOpenBaoValues(state))
	content, err := os.ReadFile(valuesPath)
	require.NoError(t, err)

	assert.Contains(t, string(content), `image: '{{ .Values.server.image.registry | default "docker.io" }}/{{ .Values.server.image.repository }}:{{ .Values.server.image.tag | default (trimPrefix "v" .Chart.AppVersion) }}'`)
	assert.NotContains(t, string(content), "openbao/openbao:2.0.1")
}

func TestGeneratePassword(t *testing.T) {
	pw, err := generatePassword(24)
	require.NoError(t, err)
	assert.Len(t, pw, 24)
	for _, c := range pw {
		assert.Contains(t, wizardPasswordLetters, string(c))
	}

	// Verify randomness across multiple invocations
	pw2, err := generatePassword(24)
	require.NoError(t, err)
	assert.NotEqual(t, pw, pw2)
}

func TestPrepareSpokeCluster_FailsWhenBootstrapCRDsMissingFromCatalog(t *testing.T) {
	err := prepareSpokeCluster(context.Background(), &Options{
		Catalog: catalog.Catalog{},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `bootstrap service "bootstrap-crds" is missing from catalog`)
}
