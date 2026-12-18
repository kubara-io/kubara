package bootstrap

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/kubara-io/kubara/internal/catalog"
	"github.com/kubara-io/kubara/internal/config"
	"github.com/kubara-io/kubara/internal/helm"
	"github.com/kubara-io/kubara/internal/k8s"
	helmRelease "helm.sh/helm/v4/pkg/release/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"

	"github.com/rs/zerolog/log"
	"golang.org/x/crypto/bcrypt"
)

const (
	prometheusAPIVersion = "monitoring.coreos.com/v1"
	argocdNamespace      = "argocd"
	fluxNamespace        = "flux-system"
)

func (o *Options) gitOpsEngine() config.GitOpsEngine {
	if o != nil && o.GitOps != nil && o.GitOps.Engine != "" {
		return o.GitOps.Engine
	}
	return config.GitOpsEngineArgoCD
}

func namespaceForEngine(engine config.GitOpsEngine) string {
	if engine == config.GitOpsEngineFlux {
		return fluxNamespace
	}
	return argocdNamespace
}

// Options for bootstrap operations
type Options struct {
	Kubeconfig             string
	PlatformComponents     string
	PlatformConfigs        string
	Local                  bool
	WithESCSSPath          string
	Credentials            *Credentials
	Catalog                catalog.Catalog
	ClusterConfig          *config.Cluster
	GitOps                 *config.GitOps
	DryRun                 bool
	Timeout                time.Duration
	ClusterName            string
	WorkDir                string
	ConfigFilePath         string
	Catalogs               []string
	CatalogOverwrite       bool
	LocalState             *LocalState
	BootstrapCatalog       string
	WizardPassword         string
	InitialKubeconfig      string
	ClusterSecretsProvider config.ClusterSecretsProvider
}

type BootstrapChart struct {
	Name            string
	Namespace       string
	Path            string
	OverlayValues   []string
	Enabled         bool
	EnsureNamespace bool
	EnsureCRD       bool
}

type LocalState struct {
	RuntimeDir             string
	KubeconfigPath         string
	KindConfigPath         string
	LoadBalancerIP         string
	BaseHost               string
	OpenBaoHost            string
	TraefikOverlayPath     string
	CertManagerValuesPath  string
	OpenBaoValuesPath      string
	ArgocdValuesPath       string
	HomerValuesPath        string
	PrometheusValuesPath   string
	KyvernoValuesPath      string
	LonghornValuesPath     string
	OAuth2ProxyValuesPath  string
	ClusterSecretStorePath string
}

const wizardPasswordLetters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func generatePassword(length int) (string, error) {
	b := make([]byte, length)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i, v := range b {
		b[i] = wizardPasswordLetters[v%byte(len(wizardPasswordLetters))]
	}
	return string(b), nil
}

// Bootstrap orchestrates the complete ArgoCD bootstrap process
func Bootstrap(ctx context.Context, opts *Options) error {
	if opts.WizardPassword == "" {
		if opts.Credentials != nil && opts.Credentials.ArgoCDPassword != "" {
			opts.WizardPassword = opts.Credentials.ArgoCDPassword
		} else {
			pw, err := generatePassword(24)
			if err != nil {
				return fmt.Errorf("generate wizard password: %w", err)
			}
			opts.WizardPassword = pw
		}
	}
	if opts.Local && opts.DryRun {
		return fmt.Errorf("--dry-run is not supported together with --local")
	}
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	if opts.ClusterConfig.Type == config.Spoke {
		return BootstrapSpoke(ctx, opts)
	}
	if opts.Local {
		if err := prepareLocalBootstrap(ctx, opts); err != nil {
			return fmt.Errorf("prepare local bootstrap: %w", err)
		}
		if opts.LocalState == nil || opts.LocalState.KubeconfigPath == "" {
			return fmt.Errorf("local bootstrap did not provide a kubeconfig path")
		}
		opts.Kubeconfig = opts.LocalState.KubeconfigPath
	}

	// Create Kubernetes client
	client, err := k8s.NewClient(k8s.Config{
		KubeconfigPath: opts.Kubeconfig,
		QPS:            50,
		Burst:          100,
		Timeout:        30 * time.Second,
		UserAgent:      "kubara-bootstrap",
	})
	if err != nil {
		return fmt.Errorf("create kubernetes client: %w", err)
	}

	engine := opts.gitOpsEngine()
	engineService, err := catalog.BootstrapServiceForEngine(string(engine))
	if err != nil {
		return err
	}
	engineNamespace := namespaceForEngine(engine)

	engineChartPath, err := chartPathForService(opts.Catalog, engineService)
	if err != nil {
		return err
	}
	crdsChartPath, err := chartPathForService(opts.Catalog, catalog.BootstrapServiceCRDs)
	if err != nil {
		return err
	}

	// Construct bootstrapCharts structs
	bootstrapCharts := []BootstrapChart{
		{
			Name:            engineService,
			Namespace:       engineNamespace,
			Path:            filepath.Join(opts.PlatformComponents, "helm", engineChartPath),
			OverlayValues:   overlayValuesForChart(opts, engineChartPath),
			Enabled:         true,
			EnsureNamespace: true,
			EnsureCRD:       true,
		},
		{
			Name:      catalog.BootstrapServiceCRDs,
			Path:      filepath.Join(opts.PlatformComponents, "helm", crdsChartPath),
			Enabled:   true,
			EnsureCRD: true,
		},
	}

	// Locate engine bootstrap chart for later use
	var engineChart BootstrapChart
	for _, c := range bootstrapCharts {
		if c.Name == engineService {
			engineChart = c
			break
		}
	}

	log.Info().Str("engine", string(engine)).Msg("Starting bootstrap process")

	// Step 1: Ensure namespaces exist
	if err := ensureNamespaces(ctx, client, opts, bootstrapCharts); err != nil {
		return fmt.Errorf("ensure namespaces: %w", err)
	}

	// Step 2: Add helm repositories
	if err := addHelmRepositories(ctx, bootstrapCharts); err != nil {
		return fmt.Errorf("add helm repositories: %w", err)
	}

	// Step 3: Update helm repositories
	if err := updateHelmDependencies(ctx, opts, bootstrapCharts); err != nil {
		return fmt.Errorf("update helm repositories: %w", err)
	}

	// Step 4: Apply CRDs
	if err := applyCRDs(ctx, client, opts, bootstrapCharts); err != nil {
		return fmt.Errorf("apply CRDs: %w", err)
	}
	// Refresh discovery/REST mapper so CRDs installed above are visible for
	// subsequent server-side apply calls in the same bootstrap run.
	client.RefreshDiscovery()

	// Step 5: Apply secrets before GitOps engine
	if err := applySecrets(ctx, client, opts); err != nil {
		return fmt.Errorf("apply secrets: %w", err)
	}

	// Step 6: Bootstrap GitOps engine
	if err := bootstrapGitOpsEngine(ctx, client, opts, engineChart); err != nil {
		return fmt.Errorf("bootstrap %s: %w", engine, err)
	}

	// Step 7: Wait for GitOps engine to be ready
	if err := waitForGitOpsEngine(ctx, client, opts, engineChart); err != nil {
		return fmt.Errorf("wait for %s readiness: %w", engine, err)
	}

	// Step 8: Print completion message
	printCompletionMessage(opts)
	log.Info().Str("engine", string(engine)).Msg("GitOps bootstrap completed successfully")
	return nil
}

func chartPathForService(cat catalog.Catalog, serviceName string) (string, error) {
	definition, exists := cat.Services[serviceName]
	if !exists {
		return "", fmt.Errorf("bootstrap service %q is missing from catalog", serviceName)
	}

	return definition.Spec.ChartPath, nil
}

func overlayValuesForChart(opts *Options, chartPath string) []string {
	chartOverlayPath := filepath.Join(opts.PlatformConfigs, opts.ClusterName, "helm", chartPath)
	valuesPaths := []string{filepath.Join(chartOverlayPath, "values.generated.yaml")}

	extraValues, err := filepath.Glob(filepath.Join(chartOverlayPath, "values-*.yaml"))
	if err == nil {
		sort.Strings(extraValues)
		valuesPaths = append(valuesPaths, extraValues...)
	}
	return valuesPaths
}

// ensureNamespaces ensures required namespaces exist
func ensureNamespaces(ctx context.Context, client *k8s.Client, opts *Options, charts []BootstrapChart) error {
	log.Info().Msg("Ensuring namespaces exist")

	for _, chart := range charts {
		if chart.EnsureNamespace {
			if err := client.EnsureNamespace(ctx, chart.Namespace, opts.DryRun); err != nil {
				return fmt.Errorf("ensure %q namespace: %w", chart.Name, err)
			}
		}
	}

	return nil
}

type Chart struct {
	Name         string            `yaml:"name"`
	Version      string            `yaml:"version"`
	Dependencies []ChartDependency `yaml:"dependencies"`
}

type ChartDependency struct {
	Name       string `yaml:"name"`
	Version    string `yaml:"version"`
	Repository string `yaml:"repository"`
}

// addHelmRepositories adds required helm repositories
func addHelmRepositories(ctx context.Context, charts []BootstrapChart) error {
	log.Info().Msg("Adding helm repositories")

	for _, chart := range charts {
		if chart.Enabled {
			chartPath := filepath.Join(chart.Path, "Chart.yaml")
			chartFile, err := os.ReadFile(chartPath)
			if err != nil {
				return fmt.Errorf("cannot open Chart.yaml for chart %q: %w", chart.Name, err)
			}

			chartSpec := Chart{}
			err = yaml.Unmarshal(chartFile, &chartSpec)
			if err != nil {
				return fmt.Errorf("cannot load Chart.yaml for chart %q: %w", chart.Name, err)
			}

			for _, dependency := range chartSpec.Dependencies {
				repo := helm.RepoOptions{Name: dependency.Name, URL: dependency.Repository}
				if err := helm.AddRepository(ctx, repo); err != nil {
					return fmt.Errorf("add helm repository %q: %w", repo.Name, err)
				}

				log.Info().Msgf("Added helm repository: %q", dependency.Name)
			}
		}
	}

	// Refresh the global repository index too. Per-alias updates can leave the
	// shared cache out of date for charts whose Chart.yaml references the
	// repository by URL rather than by the alias added above, which triggers
	// "can't get a valid version for subchart" errors on the next
	// helm dependency build.
	if err := helm.UpdateAllRepositories(ctx); err != nil {
		return fmt.Errorf("refresh helm repository index: %w", err)
	}
	log.Info().Msg("Refreshed helm repository index")

	return nil
}

// updateHelmDependencies updates dependencies for required charts
func updateHelmDependencies(ctx context.Context, opts *Options, charts []BootstrapChart) error {
	log.Info().Msg("Updating helm chart dependencies")

	for _, chart := range charts {
		if chart.Enabled {
			dep := helm.DependencyOptions{ChartPath: chart.Path, Timeout: opts.Timeout}
			if err := helm.BuildDependencies(ctx, dep); err != nil {
				return fmt.Errorf("build helm chart dependencies for %q: %w", chart.Name, err)
			}
			log.Info().Msgf("Updated helm dependencies for chart: %q", chart.Name)

		}
	}
	return nil
}

// applyCRDs applies CustomResourceDefinitions from charts
func applyCRDs(ctx context.Context, client *k8s.Client, opts *Options, charts []BootstrapChart) error {
	log.Info().Msg("Applying CRDs")

	crdManager := NewCRDManager(client)

	for _, chart := range charts {
		if !chart.EnsureCRD {
			continue
		}

		if err := crdManager.ApplyChartCRDs(ctx, chart.Path, opts.DryRun, []string{
			prometheusAPIVersion, // For prometheus-operator CRDs
		}); err != nil {
			return fmt.Errorf("applying CRDs for %q: %w", chart.Name, err)
		}

		// Get CRD names and wait for them to be established
		crdNames, err := crdManager.GetChartCRDNames(ctx, chart.Path)
		if err != nil {
			log.Warn().Err(err).Msgf("Could not get CRD names for %q, skipping wait", chart.Name)
			continue
		}

		// Skip waiting if we are in dry-run mode
		if opts.DryRun {
			log.Info().Msgf("[DRY-RUN] Skipping wait for CRDs: %q", chart.Name)
			continue
		}

		if len(crdNames) > 0 {
			if err := crdManager.WaitForCRDs(ctx, crdNames); err != nil {
				return fmt.Errorf("waiting for CRDs from %q: %w", chart.Name, err)
			}
			log.Info().Msgf("CRDs applied and established for: %q", chart.Name)
		}
	}

	return nil
}

func applyStagedManifest(
	ctx context.Context,
	client *k8s.Client,
	objects []*unstructured.Unstructured,
	applyOpts k8s.ApplyOptions,
) error {
	for _, obj := range objects {
		hook, ok := helm.ParseHook(obj)
		if !applyOpts.DryRun && ok && helm.HasHookDeletePolicy(hook, helmRelease.HookBeforeHookCreation) {
			if err := client.DeleteObjectAndWait(ctx, obj); err != nil {
				return fmt.Errorf("recreate before apply %q \"%s/%s\": %w",
					obj.GetKind(), obj.GetNamespace(), obj.GetName(), err)
			}
		}

		if err := client.ApplyObject(ctx, obj, applyOpts); err != nil {
			return fmt.Errorf("apply %q \"%s/%s\": %w",
				obj.GetKind(), obj.GetNamespace(), obj.GetName(), err)
		}
	}

	return nil
}

// bootstrapGitOpsEngine dispatches installation to the configured GitOps engine.
func bootstrapGitOpsEngine(ctx context.Context, client *k8s.Client, opts *Options, engineChart BootstrapChart) error {
	if opts.gitOpsEngine() == config.GitOpsEngineFlux {
		return bootstrapFlux(ctx, client, opts, engineChart)
	}
	return bootstrapArgoCD(ctx, client, opts, engineChart)
}

// bootstrapFlux performs the main Flux v2 installation
func bootstrapFlux(ctx context.Context, client *k8s.Client, opts *Options, fluxChart BootstrapChart) error {
	log.Info().Msg("Bootstrapping Flux")

	manifest, err := helm.Template(ctx, helm.TemplateOptions{
		ReleaseName: fluxChart.Name,
		ChartPath:   fluxChart.Path,
		Namespace:   fluxChart.Namespace,
		ValuesPaths: fluxChart.OverlayValues,
		APIVersions: []string{prometheusAPIVersion},
	})
	if err != nil {
		return fmt.Errorf("template Flux: %w", err)
	}

	plan, err := helm.PlanManifest(manifest)
	if err != nil {
		return fmt.Errorf("plan Flux manifest: %w", err)
	}

	applyOpts := k8s.DefaultApplyOptions()
	applyOpts.FieldManager = "kubara-flux-bootstrap"
	applyOpts.ForceConflicts = true
	applyOpts.DefaultNamespace = fluxChart.Namespace

	if opts.DryRun {
		log.Info().Msg("DRY RUN: Would apply Flux manifest")
		return nil
	}

	stages := []struct {
		name    string
		objects []*unstructured.Unstructured
	}{
		{name: "pre-install", objects: plan.PreInstall},
		{name: "main", objects: plan.Main},
		{name: "post-install", objects: plan.PostInstall},
	}

	for _, stage := range stages {
		if len(stage.objects) == 0 {
			continue
		}
		if err := applyStagedManifest(ctx, client, stage.objects, applyOpts); err != nil {
			return fmt.Errorf("apply %s stage: %w", stage.name, err)
		}
	}

	log.Info().Msg("Flux manifest applied successfully")
	return nil
}

// bootstrapArgoCD performs the main ArgoCD installation
func bootstrapArgoCD(ctx context.Context, client *k8s.Client, opts *Options, argoChart BootstrapChart) error {
	log.Info().Msg("Bootstrapping ArgoCD")

	// Hash the password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(opts.WizardPassword), 12)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	// Template ArgoCD with hashed password
	manifest, err := helm.Template(ctx, helm.TemplateOptions{
		ReleaseName: argoChart.Namespace,
		ChartPath:   argoChart.Path,
		Namespace:   argoChart.Namespace,
		ValuesPaths: argoChart.OverlayValues,
		APIVersions: []string{prometheusAPIVersion},
		SetArgs: []string{
			fmt.Sprintf("argo-cd.configs.secret.extra.accounts\\.wizard\\.password=%s", string(hashedPassword)),
		},
	})
	if err != nil {
		return fmt.Errorf("template ArgoCD: %w", err)
	}

	plan, err := helm.PlanManifest(manifest)
	if err != nil {
		return fmt.Errorf("plan ArgoCD manifest: %w", err)
	}

	// Apply ArgoCD manifest
	applyOpts := k8s.DefaultApplyOptions()
	applyOpts.FieldManager = "kubara-argocd-bootstrap"
	applyOpts.ForceConflicts = true
	applyOpts.DefaultNamespace = argoChart.Namespace

	// TODO: Implement proper DryRun with client
	if opts.DryRun {
		log.Info().Msg("DRY RUN: Would apply ArgoCD manifest")
		return nil
	}

	stages := []struct {
		name    string
		objects []*unstructured.Unstructured
	}{
		{name: "pre-install", objects: plan.PreInstall},
		{name: "main", objects: plan.Main},
		{name: "post-install", objects: plan.PostInstall},
	}

	for _, stage := range stages {
		if len(stage.objects) == 0 {
			continue
		}
		if err := applyStagedManifest(ctx, client, stage.objects, applyOpts); err != nil {
			return fmt.Errorf("apply %s stage: %w", stage.name, err)
		}
	}

	log.Info().Msg("ArgoCD manifest applied successfully")
	return nil
}

// waitForGitOpsEngine waits for the configured GitOps engine components to be ready.
func waitForGitOpsEngine(ctx context.Context, client *k8s.Client, opts *Options, engineChart BootstrapChart) error {
	if opts.gitOpsEngine() == config.GitOpsEngineFlux {
		return waitForFlux(ctx, client, opts, engineChart)
	}
	return waitForArgoCD(ctx, client, opts, engineChart)
}

// waitForFlux waits for core Flux v2 controllers to be ready.
func waitForFlux(ctx context.Context, client *k8s.Client, opts *Options, fluxChart BootstrapChart) error {
	if opts.DryRun {
		log.Info().Msg("Skipping wait because dry-run is set")
		return nil
	}
	log.Info().Msg("Waiting for Flux components to be ready")

	for _, deployment := range []string{"source-controller", "kustomize-controller", "helm-controller"} {
		if err := client.WaitForDeployment(ctx, fluxChart.Namespace, deployment); err != nil {
			return fmt.Errorf("wait for Flux %s: %w", deployment, err)
		}
	}

	log.Info().Msg("Flux components are ready")
	return nil
}

// waitForArgoCD waits for ArgoCD components to be ready
func waitForArgoCD(ctx context.Context, client *k8s.Client, opts *Options, argoChart BootstrapChart) error {
	if opts.DryRun {
		log.Info().Msg("Skipping wait because dry-run is set")
		return nil
	}
	log.Info().Msg("Waiting for ArgoCD components to be ready")

	// Wait for ArgoCD server pod
	if err := client.WaitForPod(ctx, argoChart.Namespace, "app.kubernetes.io/name=argocd-server"); err != nil {
		return fmt.Errorf("wait for ArgoCD server: %w", err)
	}

	// Wait for ArgoCD repo server pod
	if err := client.WaitForPod(ctx, argoChart.Namespace, "app.kubernetes.io/name=argocd-repo-server"); err != nil {
		return fmt.Errorf("wait for ArgoCD repo server: %w", err)
	}

	// Wait for ArgoCD deployment to be ready
	if err := client.WaitForDeployment(ctx, argoChart.Namespace, "argocd-server"); err != nil {
		return fmt.Errorf("wait for ArgoCD deployment: %w", err)
	}

	log.Info().Msg("ArgoCD components are ready")
	return nil
}

// applySecrets applies the bootstrap secrets
func applySecrets(ctx context.Context, client *k8s.Client, opts *Options) error {
	log.Info().Msg("Applying secrets")

	secretManager := NewSecretManager(client)

	// Apply hub cluster secrets
	if err := secretManager.CreateHubSecrets(ctx, opts); err != nil {
		return fmt.Errorf("apply hub cluster secrets: %w", err)
	}

	log.Info().Msg("Secrets applied successfully")
	return nil
}

// CompletionLogConfig contains the data needed to render the bootstrap completion output.
type CompletionLogConfig struct {
	Engine         config.GitOpsEngine
	WizardPassword string
	ClusterDNSName string
	Local          bool
	OpenBaoHost    string
}

// printCompletionMessage prints the completion message with access instructions
func printCompletionMessage(opts *Options) {
	if opts.DryRun {
		log.Info().Str("engine", string(opts.gitOpsEngine())).Msg("[DRY-RUN] GitOps bootstrap completed successfully")
	} else {
		cfg := CompletionLogConfig{
			Engine: opts.gitOpsEngine(),
		}
		if opts.ClusterConfig != nil {
			cfg.ClusterDNSName = opts.ClusterConfig.DNSName
		}
		cfg.WizardPassword = opts.WizardPassword
		cfg.Local = opts.Local
		if opts.LocalState != nil {
			cfg.OpenBaoHost = opts.LocalState.OpenBaoHost
		}
		log.Info().Msg(CreateCompletionMessage(cfg))
	}
}

func completionIngressHost(config CompletionLogConfig) string {
	return config.ClusterDNSName
}

// CreateCompletionMessage returns the formatted completion message.
func CreateCompletionMessage(cfg CompletionLogConfig) string {
	if cfg.Engine == config.GitOpsEngineFlux {
		if cfg.Local {
			return fmt.Sprintf(`
🎉 Local kubara Flux bootstrap complete!

📝 Next steps:
1. Commit and push all repository contents generated by kubara.
2. Ensure the Git repository is reachable by Flux.
   If you did not provide GITOPS_USERNAME/GITOPS_PASSWORD or GITOPS_SSH_PRIVATE_KEY_PATH, ensure the Git repository is public so Flux can pull it.

Check Flux reconciliation status with:
    kubectl --kubeconfig .local/kind.kubeconfig get gitrepository,kustomization,helmrelease -n flux-system

Useful links (once services are reconciled):
  - Flux UI: https://flux.%s
  - Portal:  https://%s
  - Grafana: https://%s/grafana (wizard / %s)
  - OpenBao: https://%s/ui

You can otherwise access Headlamp (when enabled in config.yaml) via:
    kubectl --kubeconfig .local/kind.kubeconfig port-forward svc/headlamp -n headlamp 4466:80
    then open http://localhost:4466 in your browser

Create a Headlamp login token with:
    kubectl --kubeconfig .local/kind.kubeconfig -n headlamp create token headlamp

Retrieve the generated local OpenBao root token with:
    kubectl --kubeconfig .local/kind.kubeconfig -n openbao exec openbao-0 -c openbao -- \
      sh -c "tr -d '\n\r' < /openbao/data/local-bootstrap/init.json | sed -n 's/.*\"root_token\"[[:space:]]*:[[:space:]]*\"\([^\"]*\)\".*/\1/p'"

`, cfg.ClusterDNSName, cfg.ClusterDNSName, cfg.ClusterDNSName, cfg.WizardPassword, cfg.OpenBaoHost)
		}

		fluxURLHint := ""
		if cfg.ClusterDNSName != "" {
			fluxURLHint = fmt.Sprintf(" or open: https://flux.%s (if headlamp & ingress are enabled)", cfg.ClusterDNSName)
		}
		return fmt.Sprintf(`
🎉 Flux bootstrap complete!

Flux v2 controllers are running in namespace "flux-system".

Check reconciliation status with:

    kubectl get gitrepository,kustomization,helmrelease -n flux-system

Access the Flux UI (Headlamp, when enabled in config.yaml) via:

    kubectl port-forward svc/headlamp -n headlamp 4466:80 --kubeconfig ...

Then open: http://localhost:4466%s

Create a Headlamp login token with:

    kubectl -n headlamp create token headlamp --kubeconfig ...

📝 Next steps:
1. Ensure all generated files are committed and pushed to your Git repository
2. Monitor HelmRelease reconciliation in namespace flux-system
3. Set up monitoring and logging as needed`, fluxURLHint)
	}

	if cfg.Local {
		return fmt.Sprintf(`
🎉 Local kubara bootstrap complete!

📝 Next steps:
1. Commit and push all repository contents generated by kubara.
2. Ensure the Git repository is reachable by Argo CD.
   If you did not provide both GITOPS_PASSWORD or GITOPS_SSH_PRIVATE_KEY_PATH, ensure the Git repository is public so Argo CD can pull it.

Argo CD should be reachable in a couple of minutes via:
    https://%s/argocd

You can otherwise immediately access the Argo CD UI via:
    kubectl --kubeconfig .local/kind.kubeconfig port-forward svc/argocd-server -n argocd 8080:443
    then open http://localhost:8080/argocd in your browser

Log in with:
    wizard / %s

Other useful links:
  - Portal:  https://%s
  - OpenBao: https://%s/ui

Retrieve the generated local OpenBao root token with:
    kubectl --kubeconfig .local/kind.kubeconfig -n openbao exec openbao-0 -c openbao -- \
      sh -c "tr -d '\n\r' < /openbao/data/local-bootstrap/init.json | sed -n 's/.*\"root_token\"[[:space:]]*:[[:space:]]*\"\([^\"]*\)\".*/\1/p'"

`, cfg.ClusterDNSName, cfg.WizardPassword, cfg.ClusterDNSName, cfg.OpenBaoHost)
	}

	formattedOutput := ""
	ingressHost := completionIngressHost(cfg)
	if ingressHost != "" {
		formattedOutput = fmt.Sprintf(" or try: https://%s/argocd (if ingress is running)", ingressHost)
	}

	return fmt.Sprintf(`
🎉 ArgoCD bootstrap complete!

You can access the Argo CD UI with user "wizard" and your chosen password "%s" at:

    kubectl port-forward svc/argocd-server -n argocd 8080:443 --kubeconfig ...

Then open: http://localhost:8080/argocd%s

📝 Next steps:
1. Log in with username: wizard
2. Configure your applications
3. Set up monitoring and logging as needed`, cfg.WizardPassword, formattedOutput)
}
