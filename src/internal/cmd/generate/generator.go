package generate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kubara-io/kubara/internal/catalog"
	"github.com/kubara-io/kubara/internal/config"
	"github.com/kubara-io/kubara/internal/render"
	"github.com/kubara-io/kubara/internal/service"

	"github.com/fatih/color"
	libtemplate "github.com/kubara-io/libkubara/template"
	"github.com/rs/zerolog/log"
)

type Options struct {
	Context            context.Context
	TemplateType       render.TemplateType
	DryRun             bool
	CWD                string
	ConfigFilePath     string
	Catalogs           []string
	CatalogOverwrite   bool
	PlatformComponents string
	PlatformConfigs    string
}

type buildContext struct {
	Catalog         catalog.Catalog
	Spokes          []config.SpokeCluster
	GitOps          *config.GitOps
	GitOpsOverrides *config.GitOpsOverrides
	PlatformConfigs string
}

// discoverExtraValuesFiles scans platform-configs/<cluster>/helm/<chartPath>/ for user-managed
// override files (values-*.yaml) and returns them keyed by chartPath.
func discoverExtraValuesFiles(platformConfigsDir, clusterName string) map[string][]string {
	result := map[string][]string{}
	if platformConfigsDir == "" || clusterName == "" {
		return result
	}

	helmDir := filepath.Join(platformConfigsDir, clusterName, render.Helm.String())
	entries, err := os.ReadDir(helmDir)
	if err != nil {
		return result
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		chartPath := entry.Name()
		chartEntries, err := os.ReadDir(filepath.Join(helmDir, chartPath))
		if err != nil {
			continue
		}

		var files []string
		for _, f := range chartEntries {
			if f.IsDir() {
				continue
			}
			name := f.Name()
			if strings.HasPrefix(name, "values-") && strings.HasSuffix(name, ".yaml") {
				files = append(files, name)
			}
		}
		if len(files) > 0 {
			result[chartPath] = files
		}
	}
	return result
}

// getSpokeClusters returns a list of all spoke clusters formatted for template rendering.
func getSpokeClusters(spokes []config.SpokeCluster, platformConfigsDir string) ([]map[string]any, error) {
	spokeMaps := make([]map[string]any, 0, len(spokes))
	for _, spoke := range spokes {
		if spoke.Type == "" {
			spoke.Type = config.Spoke
		}

		spokeMap, err := toJSONMap(spoke)
		if err != nil {
			return nil, fmt.Errorf("convert spoke %q to map: %w", spoke.Name, err)
		}
		spokeMap["extraValuesFiles"] = discoverExtraValuesFiles(platformConfigsDir, spoke.Name)
		spokeMaps = append(spokeMaps, spokeMap)
	}
	return spokeMaps, nil
}

// buildTemplateContext creates a map for rendering templates for a specific cluster based on the build context provided
// if it is called with a hub cluster, the map contains also the full context of the spokes
func buildTemplateContext(cluster config.Cluster, bctx buildContext) (map[string]any, error) {
	clusterMap, err := toJSONMap(cluster)
	if err != nil {
		return nil, fmt.Errorf("convert cluster config to map: %w", err)
	}
	if bctx.GitOpsOverrides != nil {
		overridesMap, err := toJSONMap(bctx.GitOpsOverrides)
		if err != nil {
			return nil, fmt.Errorf("convert gitopsOverrides for cluster %q to map: %w", cluster.Name, err)
		}
		clusterMap["gitopsOverrides"] = overridesMap
	}
	clusterMap["extraValuesFiles"] = discoverExtraValuesFiles(bctx.PlatformConfigs, cluster.Name)
	if cluster.Terraform == nil {
		clusterMap["terraform"] = map[string]any{
			"provider": config.TerraformProviderNone,
		}
	}
	if cluster.Type != config.Spoke {
		if bctx.GitOps == nil {
			return nil, fmt.Errorf("hub cluster %q requires top-level spec.gitops configuration (e.g. engine: argocd or flux)", cluster.Name)
		}
		// Synthesize cluster.argocd in the template context for backwards compatibility with older catalogs.
		legacyArgoCD := &config.ArgoCD{
			SelfManaged:    bctx.GitOps.SelfManaged,
			Repo:           bctx.GitOps.Repo,
			HelmRepo:       bctx.GitOps.HelmRepo,
			ClusterSecrets: bctx.GitOps.ClusterSecrets,
		}
		argocd, err := toJSONMap(legacyArgoCD)
		if err != nil {
			return nil, fmt.Errorf("convert legacy cluster.argocd template context for cluster %q: %w", cluster.Name, err)
		}
		if _, configured := argocd["helmRepo"]; !configured {
			argocd["helmRepo"] = map[string]any{"url": ""}
		}
		clusterMap["argocd"] = argocd
	}

	data := libtemplate.NewData()
	if err := data.Namespace("cluster", clusterMap); err != nil {
		return nil, err
	}
	if err := data.Namespace("catalog", resolveCatalog(bctx.Catalog)); err != nil {
		return nil, err
	}
	if bctx.GitOps != nil {
		gitopsMap, err := toJSONMap(bctx.GitOps)
		if err != nil {
			return nil, fmt.Errorf("convert GitOps config to map: %w", err)
		}
		if _, configured := gitopsMap["helmRepo"]; !configured {
			gitopsMap["helmRepo"] = map[string]any{"url": ""}
		}
		if err := data.Namespace("gitops", gitopsMap); err != nil {
			return nil, err
		}
	}
	if cluster.Type == config.Hub {
		spokes, err := getSpokeClusters(bctx.Spokes, bctx.PlatformConfigs)
		if err != nil {
			return nil, err
		}
		if err := data.Namespace("spokes", spokes); err != nil {
			return nil, err
		}
	}
	context, err := data.Build()
	if err != nil {
		return nil, err
	}
	return context, nil
}

func (o *Options) resolveOutputPath(result render.TemplateResult, clusterName string) string {
	trimmedPath := render.StripProviderPath(result.Path)
	trimmedPath = strings.TrimSuffix(trimmedPath, ".tplt")
	trimmedPath = strings.ReplaceAll(trimmedPath, render.DefaultPlatformComponentsPath, o.PlatformComponents)
	trimmedPath = strings.ReplaceAll(trimmedPath, render.DefaultPlatformConfigsPath, fmt.Sprintf("%s/%s", o.PlatformConfigs, clusterName))
	return trimmedPath
}

func supportedProviderList() string {
	supported := config.SupportedTerraformProviders()
	providers := make([]string, 0, len(supported))
	for _, provider := range supported {
		providers = append(providers, string(provider))
	}
	return strings.Join(providers, ", ")
}

func resolveProvider(clusterBlock config.Cluster, requireTerraform bool) (string, error) {
	if clusterBlock.Terraform == nil {
		if requireTerraform {
			return "", fmt.Errorf("cluster %q is missing terraform configuration", clusterBlock.Name)
		}
		return "", nil
	}
	provider := clusterBlock.Terraform.Provider
	if provider == config.TerraformProviderNone {
		if requireTerraform {
			return "", fmt.Errorf("cluster %q has terraform provider %q; configure one of: %q", clusterBlock.Name, provider, supportedProviderList())
		}
		return "", nil
	}
	if provider == "" {
		if requireTerraform {
			return "", fmt.Errorf("cluster %q has a terraform block but no provider specified", clusterBlock.Name)
		}
		return "", nil
	}
	if !provider.IsSupported() {
		return "", fmt.Errorf("unsupported provider %q for cluster %q; supported providers: %q", provider, clusterBlock.Name, supportedProviderList())
	}
	return string(provider), nil
}

func resolveCatalog(cat catalog.Catalog) map[string]any {
	if cat.Services == nil {
		return map[string]any{
			"services": map[string]any{},
		}
	}

	services := make(map[string]any, len(cat.Services))
	for serviceName, service := range cat.Services {
		services[serviceName] = map[string]any{
			"status":       service.Spec.Status,
			"chartPath":    service.Spec.ChartPath,
			"clusterTypes": service.Spec.ClusterTypes,
		}
	}

	return map[string]any{
		"services": services,
	}
}

func toJSONMap(value any) (map[string]any, error) {
	rawJSON, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}

	var out map[string]any
	if err := json.Unmarshal(rawJSON, &out); err != nil {
		return nil, err
	}

	return out, nil
}

func (o *Options) cleanupOldFiles() error {
	if o.DryRun {
		return nil
	}

	var deletePaths []string
	if o.TemplateType != render.Helm {
		deletePaths = append(deletePaths, filepath.Join(o.PlatformComponents, render.Terraform.String()))
	}
	if o.TemplateType != render.Terraform {
		deletePaths = append(deletePaths, filepath.Join(o.PlatformComponents, render.Helm.String()))
	}
	for _, deletePath := range deletePaths {
		if err := os.RemoveAll(deletePath); err != nil {
			return fmt.Errorf("removing directory %q: %w", deletePath, err)
		}
	}
	return nil
}

func (o *Options) writeTemplateResults(results []render.TemplateResult) error {
	for _, t := range results {
		if o.DryRun {
			fmt.Println("DRY-RUN: " + t.Path)
			continue
		}

		err := os.MkdirAll(filepath.Dir(t.Path), 0750)
		if err != nil && !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("create template directory: %w", err)
		}

		err = os.WriteFile(t.Path, []byte(t.Content), 0644)
		if err != nil {
			return fmt.Errorf("write template file: %w", err)
		}
	}
	return nil
}

func buildChartPathServiceIndex(cat catalog.Catalog) map[string]string {
	index := make(map[string]string, len(cat.Services))
	for serviceName, definition := range cat.Services {
		index[definition.Spec.ChartPath] = serviceName
	}
	return index
}

func serviceNameFromTemplatePath(chartPathServiceIndex map[string]string, path string) string {
	pathParts := strings.Split(filepath.ToSlash(path), "/")
	if len(pathParts) < 4 {
		return ""
	}

	switch {
	case pathParts[0] == render.DefaultPlatformComponentsPath && pathParts[1] == render.Helm.String():
		return chartPathServiceIndex[pathParts[2]]
	case len(pathParts) >= 4 && pathParts[0] == render.DefaultPlatformConfigsPath && pathParts[1] == render.Helm.String():
		return chartPathServiceIndex[pathParts[2]]
	default:
		return ""
	}
}

func buildServiceTemplateFilter(cluster config.Cluster, cat catalog.Catalog, engine config.GitOpsEngine) (render.TemplatePathPredicate, error) {
	chartPathServiceIndex := buildChartPathServiceIndex(cat)
	activeEngineService, err := catalog.BootstrapServiceForEngine(string(engine))
	if err != nil {
		return nil, err
	}

	return func(path string) bool {
		serviceName := serviceNameFromTemplatePath(chartPathServiceIndex, path)
		if serviceName == "" {
			return true
		}

		def, exists := cat.Services[serviceName]
		if exists && cluster.Type != "" && len(def.Spec.ClusterTypes) > 0 && !slices.Contains(def.Spec.ClusterTypes, string(cluster.Type)) {
			return false
		}

		if catalog.IsBootstrapService(serviceName) {
			if catalog.IsGitOpsEngineBootstrapService(serviceName) {
				return serviceName == activeEngineService
			}
			return true
		}

		svc, ok := cluster.Services[serviceName]
		return ok && svc.Status == service.StatusEnabled
	}, nil
}

func (o *Options) removeStaleTemplateFiles(stalePaths []string) error {
	for _, p := range stalePaths {
		if o.DryRun {
			if _, err := os.Stat(p); err == nil {
				fmt.Println("DRY-RUN DELETE: " + p)
			}
			continue
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove empty template file %q: %w", p, err)
		}
	}
	return nil
}

// processClusters loads config, validates, and generates template results for all clusters.
func (o *Options) processClusters() ([]render.TemplateResult, []string, error) {
	catalogOptions := catalog.LoadOptions{
		CWD:       o.CWD,
		Catalogs:  o.Catalogs,
		Overwrite: o.CatalogOverwrite,
	}

	cs := config.NewConfigStore(o.CWD, o.ConfigFilePath, catalogOptions)
	if CnfLoadErr := cs.Load(); CnfLoadErr != nil {
		return nil, nil, fmt.Errorf("load config: %w", CnfLoadErr)
	}

	cnf := cs.GetConfig()
	var allResults []render.TemplateResult
	resultIndex := make(map[string]int)
	resultCluster := make(map[string]string)
	emptyPaths := make(map[string]struct{})

	type clusterTarget struct {
		cluster         config.Cluster
		gitopsOverrides *config.GitOpsOverrides
	}
	targets := make([]clusterTarget, 0, 1+len(cnf.Spokes))
	targets = append(targets, clusterTarget{cluster: cnf.Hub})
	for _, spoke := range cnf.Spokes {
		targets = append(targets, clusterTarget{
			cluster:         spoke.Cluster,
			gitopsOverrides: spoke.GitOpsOverrides,
		})
	}

	for _, target := range targets {
		cluster := target.cluster
		if cluster.Name != filepath.Base(cluster.Name) || cluster.Name == "." || cluster.Name == ".." {
			return nil, nil, fmt.Errorf("cluster name %q must be a path-safe name", cluster.Name)
		}
		cat, err := cs.GetCatalogForCluster(cluster)
		if err != nil {
			return nil, nil, fmt.Errorf("load catalog for cluster %q: %w", cluster.Name, err)
		}

		tmplContext, err := buildTemplateContext(cluster, buildContext{
			Catalog:         cat,
			Spokes:          cnf.Spokes,
			GitOps:          cnf.GitOps,
			GitOpsOverrides: target.gitopsOverrides,
			PlatformConfigs: o.PlatformConfigs,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("build template context for cluster %q: %w", cluster.Name, err)
		}

		provider := ""
		templateType := o.TemplateType
		if o.TemplateType == render.Terraform {
			provider, err = resolveProvider(cluster, true)
			if err != nil {
				return nil, nil, fmt.Errorf("resolve provider for cluster %q: %w", cluster.Name, err)
			}
		}
		if o.TemplateType == render.All {
			provider, err = resolveProvider(cluster, false)
			if err != nil {
				return nil, nil, fmt.Errorf("resolve provider for cluster %q: %w", cluster.Name, err)
			}
		}
		engine := config.GitOpsEngineArgoCD
		if cnf.GitOps != nil && cnf.GitOps.Engine != "" {
			engine = cnf.GitOps.Engine
		}
		if cluster.Type == config.Hub && o.TemplateType != render.Terraform {
			activeEngineService, err := catalog.BootstrapServiceForEngine(string(engine))
			if err != nil {
				return nil, nil, err
			}
			if _, exists := cat.Services[activeEngineService]; !exists {
				return nil, nil, fmt.Errorf(
					"bootstrap service %q for GitOps engine %q is missing from catalog; update spec.bootstrapCatalog",
					activeEngineService,
					engine,
				)
			}
		}
		pathPredicate, err := buildServiceTemplateFilter(cluster, cat, engine)
		if err != nil {
			return nil, nil, err
		}
		if o.TemplateType == render.All && provider == "" {
			enabledPath := pathPredicate
			pathPredicate = func(path string) bool {
				parts := strings.Split(filepath.ToSlash(path), "/")
				if len(parts) > 1 && parts[1] == render.Terraform.String() {
					return false
				}
				return enabledPath(path)
			}
		}

		clusterTplResults, err := render.TemplateFiles(
			render.TemplateOptions{
				Context:        o.Context,
				Type:           templateType,
				Provider:       provider,
				CatalogOptions: config.CatalogLoadOptions(cnf, cluster, catalogOptions),
				Data:           tmplContext,
				PathPredicate:  pathPredicate,
			},
		)
		if err != nil {
			return nil, nil, fmt.Errorf("template files: %w", err)
		}

		for _, result := range clusterTplResults {
			if result.Error != nil {
				return nil, nil, fmt.Errorf("template error: %w", result.Error)
			}
			resolvedPath := filepath.Clean(o.resolveOutputPath(result, cluster.Name))
			if strings.HasSuffix(result.Path, ".tplt") && strings.TrimSpace(result.Content) == "" {
				emptyPaths[resolvedPath] = struct{}{}
				continue
			}
			result.Path = resolvedPath
			if index, exists := resultIndex[result.Path]; exists {
				if allResults[index].Content != result.Content {
					return nil, nil, fmt.Errorf(
						"clusters %q and %q generate conflicting content for %q",
						resultCluster[result.Path],
						cluster.Name,
						result.Path,
					)
				}
				continue
			}
			resultIndex[result.Path] = len(allResults)
			resultCluster[result.Path] = cluster.Name
			allResults = append(allResults, result)
		}
	}

	stalePaths := make([]string, 0, len(emptyPaths))
	for p := range emptyPaths {
		if _, rendered := resultIndex[p]; !rendered {
			stalePaths = append(stalePaths, p)
		}
	}
	slices.Sort(stalePaths)

	return allResults, stalePaths, nil
}

func (o *Options) Run() error {
	allResults, stalePaths, errProcess := o.processClusters()
	if errProcess != nil {
		return errProcess
	}

	if errCleanup := o.cleanupOldFiles(); errCleanup != nil {
		return fmt.Errorf("cleanup old files: %w", errCleanup)
	}

	if errRemove := o.removeStaleTemplateFiles(stalePaths); errRemove != nil {
		return fmt.Errorf("remove stale template files: %w", errRemove)
	}

	if errWriteTpls := o.writeTemplateResults(allResults); errWriteTpls != nil {
		return fmt.Errorf("generate files: %w", errWriteTpls)
	}

	if o.DryRun {
		log.Info().Msg("DRY-RUN successful.")
		return nil
	}
	log.Info().Msg("All files generated successfully.")
	_, err := color.New(color.FgGreen).Println("✅ Templating complete! Don't forget to PUSH the changes to apply them!")
	if err != nil {
		return err
	}
	log.Info().Msg("Next steps: commit and push your changes to Git, then run 'kubara bootstrap <cluster-name>'.")
	return nil
}
