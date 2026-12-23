| status       | date       | decision-makers | consulted   | informed |
|:-------------|:-----------|:----------------|:------------|:---------|
| **proposed** | 2026-12-23 | kubara-Team     | kubara-Team | -        |

# Flux v2 Engine Support and Multi-Engine Bootstrap

## Context and Problem Statement

[ADR-0006](ADR-0006-generic-gitops-engine.md) moved `gitops:` to the top level of `PlatformSetup` with the goal of supporting multiple GitOps engines (starting with Flux v2 alongside Argo CD) without hardcoding engine logic in Go. However, two major gaps remain before Flux v2 is actually usable end-to-end:

1. **Flux catalog architecture (DRY and WET):** Flux organizes clusters and services differently from Argo CD. Idiomatic Flux repositories use `kustomization.yaml` hierarchies (e.g., per-cluster and per-service `kustomization.yaml` files) reconciled by Flux's `kustomize-controller`, and Flux supports both **DRY** (`HelmRepository` / `HelmChart` / `HelmRelease` via `helm-controller`) and **WET** (`Kustomization` pointing at plain YAML via `kustomize-controller`).
2. **Engine-coupled `kubara bootstrap`:** `src/internal/cmd/bootstrap/` still hardcodes Argo CD pod/deployment readiness checks and Argo-labeled repository secrets (`argocd.argoproj.io/secret-type: repository`). Even in WET mode, Day-0 bootstrapping needs engine-specific installation, repository credentials, and health checks.

## Decision Drivers

* **User flexibility (DRY and WET on Flux):** Flux natively supports both Helm (`HelmRelease`) and plain manifests (`Kustomization`); users should be able to choose `gitops.rendering.mode: dry | hydrated` on Flux just as they do on Argo CD.
* **Idiomatic Flux structure without bloating the CLI:** Emit standard Flux `kustomization.yaml` hierarchies via catalog templates—do **not** embed `sigs.k8s.io/kustomize/api` in `kubara` just to generate Flux manifests.
* **Strict Catalog Boundary:** Keep Flux CR templates (`GitRepository`, `OCIRepository`, `HelmRelease`, `Kustomization`, `kustomization.yaml`) in the bootstrap catalog driven by `.componentGraph` ([ADR-0007](ADR-0007-declarative-service-metadata-and-component-graph.md)).
* **Clean multi-engine Day-0 bootstrap:** Abstract Day-0 secret creation, engine install, and readiness verification behind an engine adapter contract in `kubara bootstrap` so future engines (`argocd-agent`, Project Sveltos) plug in cleanly.

## Considered Options

* **Option 1: Support Flux in WET mode only.** Restrict Flux users to `rendering.mode: hydrated` using Flux `Kustomization` CRs, avoiding `HelmRelease` templates.
* **Option 2: Support Flux in both DRY and WET modes via bootstrap catalog templates + pluggable `kubara bootstrap` engine adapters.** Use `.componentGraph` to drive idiomatic Flux `kustomization.yaml` composition for both `HelmRelease` (DRY) and `Kustomization` (WET), and introduce a small Go `BootstrapAdapter` interface for Day-0 engine setup and health checks.

## Decision Outcome

Chosen option: "**Option 2: Support Flux in both DRY and WET modes via bootstrap catalog templates + pluggable `kubara bootstrap` engine adapters**", because it gives Flux users the same declarative DRY/WET flexibility as Argo CD while keeping all engine CR definitions inside the bootstrap catalog.

### Architectural Design

#### 1. Enable `gitops.engine: flux` in `PlatformSetup`

Add `GitOpsEngineFlux = "flux"` to the `GitOpsEngine` enum in `src/internal/config/types.go` and regenerate the `PlatformSetup` CRD.

#### 2. Idiomatic Flux Catalog Layout (`kustomization.yaml` Composition)

The Flux bootstrap catalog consumes `.componentGraph` ([ADR-0007](ADR-0007-declarative-service-metadata-and-component-graph.md)) and generates standard Flux GitOps directories—purely via Go templates (no embedded Kustomize Go API required):

* **Cluster entrypoint:** A cluster-level `kustomization.yaml` selects the Flux resources enabled for `hub` and each spoke.
* **CRD components (both DRY and WET):** For every `<service>-crds` component ([ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md)), emit a Flux `Kustomization` pointing at `platform-components/crds/<service>/<version>/` with `prune: false`, `wait: true`, and Server-Side Apply.
* **Flux DRY (`rendering.mode: dry`):**
  * Emit `GitRepository` (or `OCIRepository`) sources plus `HelmChart` / `HelmRelease` CRs referencing `platform-components/helm/<path>` with `crds: Skip`, values layered from `platform-configs/<cluster>/helm/<service>/`, and `spec.dependsOn` referencing `<service>-crds` and service dependencies.
* **Flux WET (`rendering.mode: hydrated`):**
  * Emit Flux `Kustomization` CRs pointing at `rendered/<cluster>/<service>/app/` (plus `pre-sync/` and `post-sync/` `Kustomization`s when present, chained via `spec.dependsOn` and `wait: true`).
  * Respect service-level `dependsOn`, `prune: true` (on app components), and `gitopsOverrides` (`targetRevision`, `path`).
* **Multi-cluster topologies:**
  * **Hub-push spokes:** Set `spec.kubeConfig` on spoke `Kustomization` / `HelmRelease` CRs pointing to the spoke's kubeconfig secret on the hub.
  * **Autonomous spokes:** Emit per-spoke bootstrap paths so a local Flux instance reconciles only its cluster directory.

#### 3. Multi-Engine `kubara bootstrap` Adapter Contract

Refactor `src/internal/cmd/bootstrap/` to dispatch Day-0 operations through a narrow `EngineAdapter` interface keyed by `config.Spec.GitOps.Engine`:

* **Pre-apply CRDs:** Engine-neutral step applying bootstrap CRDs from `platform-components/crds/`.
* **Create repository/cluster secrets:** Engine-specific secret shapes (e.g., Argo CD `argocd.argoproj.io/secret-type: repository` vs. Flux `GitRepository` auth secret format).
* **Install & verify readiness:** Engine-specific controller readiness checks (e.g., Argo CD server/repo-server/application-controller vs. Flux `source-controller`, `kustomize-controller`, `helm-controller`).
* **Apply root sync object:** Apply the initial hub root resource (`Application` for Argo CD; `GitRepository` + root `Kustomization` for Flux), after which the GitOps engine owns full cluster lifecycle.

> **Open design items to refine during review:**
> 1. **Flux DRY values layering:** Confirm the cleanest way to pass kubara's 4-layer values (`values.yaml`, `values.generated.yaml`, `additional-values.yaml`, `values-*.yaml`) into Flux `HelmRelease` (via `spec.chart.spec.valuesFiles` on `GitRepository`-backed charts vs. `valuesFrom` ConfigMaps).
> 2. **Flux installation source:** Confirm whether the Flux bootstrap catalog installs Flux controllers via the upstream `flux2` Helm chart (`fluxcd-community/flux2`) or pre-packaged Flux manifests (`sourceType: manifests`).

### Non-Goals

Specifically out of scope for this ADR:

* Embedding `sigs.k8s.io/kustomize/api` inside `kubara` for catalog service rendering.
* Project Sveltos or `argocd-agent` implementations (the adapter interface leaves room for them without designing them speculatively).
* OCI output sink implementation ([ADR-0012](ADR-0012-pluggable-output-sinks-and-render-lockfile.md)).

### Consequences

* **Good**, because [ADR-0006](ADR-0006-generic-gitops-engine.md) is realized end-to-end with a second production GitOps engine.
* **Good**, because Flux users get idiomatic `kustomization.yaml` layouts and can freely choose between DRY (`HelmRelease`) and WET (`Kustomization`).
* **Good**, because `kubara bootstrap` stops hardcoding Argo CD secret labels and deployment names in its core flow.
* **Neutral**, because `kubara bootstrap` retains small, explicit Go adapters per supported engine for Day-0 readiness checks and secret schemas (where Kubernetes runtime probing is inherently imperative).
* **Bad**, because supporting both DRY and WET on Flux expands the catalog CI test matrix (`Argo DRY`, `Argo WET`, `Flux DRY`, `Flux WET`).

### Confirmation

* Unit tests in `src/internal/cmd/bootstrap/` verifying engine adapter selection and secret formatting for both `argocd` and `flux`.
* `kubara generate --check` passes for Flux DRY and Flux WET fixtures (hub + spoke).
* Kind integration tests verifying `kubara bootstrap` and full reconciliation convergence for Flux WET and Flux DRY.

---

## Pros and Cons of the Options

### Option 1: Flux WET-only

* **Good**, because it avoids `HelmRelease` template complexity and cuts the Flux test matrix in half.
* **Bad**, because it denies Flux users native `HelmRelease` workflows and breaks symmetry with Argo CD's declarative `dry | hydrated` choice.

### Option 2: Flux DRY + WET via catalog templates and `BootstrapAdapter`

* **Good**, because users choose rendering mode independently of their GitOps engine.
* **Good**, because idiomatic `kustomization.yaml` composition lives purely in catalog templates without adding `kustomize/api` to `go.mod`.
* **Bad**, because Flux DRY `HelmRelease` values layering requires careful template design and ongoing CI coverage alongside WET mode.

## More Information

* Realizes [ADR-0006](ADR-0006-generic-gitops-engine.md).
* Builds on [ADR-0007](ADR-0007-declarative-service-metadata-and-component-graph.md), [ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md), and [ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md).
