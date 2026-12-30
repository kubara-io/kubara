| status       | date       | decision-makers | consulted          | informed           |
|--------------|------------|-----------------|--------------------|--------------------|
| **accepted** | 2026-12-18 | kubara-Team     |                    |                    |

# Support multiple GitOps engines and top-level GitOps configuration

## Context and problem

Kubara originally tied everything directly to Argo CD and put the settings inside each cluster entry (`clusters[].argocd`):
- The cluster configuration required an `argocd` block (`src/internal/config/types.go:65`).
- Environment variables specifically named Argo CD, such as `ARGOCD_GIT_HTTPS_URL` and `ARGOCD_WIZARD_ACCOUNT_PASSWORD` (`src/internal/envconfig/env.go:39-42`).
- The catalog code hardcoded `BootstrapServiceArgoCD = "argo-cd"` (`src/internal/catalog/bootstrap.go:10`).
- The bootstrap command directly checked for Argo CD pods and deployments (`src/internal/cmd/bootstrap/bootstrap.go:178-186`).
- Git repository secrets used hardcoded Argo CD labels (`argocd.argoproj.io/secret-type: repository`, `src/internal/cmd/bootstrap/secrets.go:117-120`).

### Platform rule
kubara always follows one rule for clusters:
> **A configuration has exactly one `hub` cluster and zero or more `spoke` clusters.**

This brings up a question: **Should GitOps settings sit at the top of the file (`gitops:`) or stay inside each cluster entry (`clusters[].gitops`)?**

We also want to support other tools like [Flux v2](https://fluxcd.io/flux/concepts/), [Projectsveltos](https://projectsveltos.github.io/sveltos/), and [argocd-agent](https://github.com/argoproj-labs/argocd-agent). To do that cleanly, kubara needs a general way to handle GitOps without tying Go code to any single tool.

## Goals

1. **Match the single-hub setup.** The GitOps engine runs on the hub cluster. Global settings like repository URLs and credentials belong at the top level.
2. **Remove repeated settings.** Stop copying the same repository URLs and branch names into every spoke cluster.
3. **Support multiple engines.** Let users choose their engine, like `engine: argocd` or `engine: flux`.
4. **Follow catalog boundaries.** Keep tool-specific logic in catalog files and templates, not in Go code (`ADR-0002`).
5. **Clean bootstrap process.** Install, configure, and check the health of any engine using catalog metadata.

---

## Evaluation: top-level `gitops:` vs per-cluster `clusters[].gitops`

### 1. Does a spoke cluster need GitOps settings?

Looking at how GitOps tools work in multi-cluster setups:

| Setup | Hub role | Spoke role | What the spoke needs in config |
| :--- | :--- | :--- | :--- |
| **Standard push** (Argo CD ApplicationSet, Flux remote kubeconfig) | Runs the engine, keeps repo secrets, and applies manifests directly to spokes using remote kubeconfigs. | Passive target. Runs no GitOps controllers. | **Nothing.** The hub only needs cluster access secrets. |
| **Agent mode** (Argo CD Agent in managed mode) | Runs Argo CD and the agent principal server. Sends sync jobs to spokes. | Runs a small agent that calls home to the hub over mTLS. | **Derived automatically.** Spoke connection info comes from hub DNS and certificates. |
| **Autonomous edge** (Autonomous Argo CD Agent or local Flux) | Runs the main dashboard and stores base templates. | Runs a local engine that syncs its own cluster folder (like `clusters/<spoke-name>/`). | **Only path or branch overrides.** The main repo settings remain the same. |

In all cases, the GitOps engine belongs to the **hub**. Placing `gitops` inside each cluster was a design mistake from early single-cluster versions.

---

### 2. Comparing the two options

#### Top-level `gitops:` and `hub:` (selected)
- **Clear single source**: Repository URLs and credentials are typed once.
- **Clear separation**: The `hub` gets a dedicated block and `clusters` gets renamed to `spokes`
- **Enforces the hub model**: Prevents conflicting engine choices in the same repository.
- **Simpler spoke entries**: Spoke clusters only list their stage, DNS, catalogs, and enabled services.
- **Handles overrides easily**: If a spoke needs a different branch, use the `gitopsOverrides` struct and its subfields (like `targetRevision: staging`).

#### Per-cluster `clusters[].gitops` (old approach)
- **Too much repetition.** 20 spoke clusters mean repeating the same repository block 20 times.
- **Confusing.** Makes it look like every spoke runs its own GitOps server.
- **High risk of mistakes.** Different spoke entries can accidentally point to different repositories or engines.

---

## Target configuration schema (`config.yaml`)

### Key changes
- A top-level `gitops:` section (under `spec:` in `PlatformSetup`) holds all GitOps engine settings, repository links, credentials, and extra fleet tools.
- A top-level `hub:` section holds all settings for the hub cluster, as there can always be only a single hub per config file.
- The `clusters[]` array no longer contains `argocd` blocks nor the `hub` and can therefore be renamed to `spokes[]`.
- Clusters don't specify a type field anymore because it is implicitly derived from their config location.
- Spoke clusters only specify cluster-specific information (stage, DNS, catalogs, enabled services).
- An optional `gitopsOverrides` struct on a spoke cluster allows for setting gitops options like tracking a different git branch or revision when needed.

---

## Configuration examples

> The examples below show the contents of `spec:` inside a `kubara.io/v1alpha7` `PlatformSetup` document (`config.yaml`).

### 1. Standard hub with spokes (Argo CD push)

```yaml
# Top-level GitOps engine running on the hub cluster
gitops:
  engine: argocd
  selfManaged: enabled
  repo:
    authMode: https
    git:
      configs:
        url: https://github.com/my-org/platform-configs.git
        targetRevision: main
      components:
        url: https://github.com/my-org/platform-components.git
        targetRevision: main
  helmRepo:
    url: https://charts.example.com

hub:
  name: management-hub
  stage: prod
  dnsName: hub.example.com
  catalogs:
    - oci://ghcr.io/kubara-io/catalogs/general:2.3.0
  services:
    cert-manager:
      status: enabled
    traefik:
      status: enabled

# Spoke clusters: Managed from the hub
spokes:
  - name: workload-spoke-01
    stage: prod
    dnsName: spoke01.example.com
    catalogs:
      - oci://ghcr.io/kubara-io/catalogs/general:2.3.0
    services:
      cert-manager:
        status: enabled
      traefik:
        status: enabled

  # Spoke cluster using a different git branch
  - name: workload-spoke-staging
    stage: staging
    dnsName: spoke-stage.example.com
    gitopsOverrides:
      targetRevision: stage-branch
    catalogs:
      - oci://ghcr.io/kubara-io/catalogs/general:2.3.0
    services:
      cert-manager:
        status: enabled
```

### 2. Pure Flux v2 setup

```yaml
gitops:
  engine: flux
  selfManaged: enabled
  repo:
    authMode: https
    git:
      configs:
        url: https://github.com/my-org/platform-configs.git
        targetRevision: main
      components:
        url: https://github.com/my-org/platform-components.git
        targetRevision: main

hub:
  name: flux-hub
  stage: prod
  dnsName: flux-hub.example.com
  catalogs:
    - oci://ghcr.io/kubara-io/catalogs/general:2.3.0
  services:
    cert-manager:
      status: enabled

spokes:
  - name: flux-spoke-01
    stage: dev
    dnsName: spoke01.dev.example.com
    catalogs:
      - oci://ghcr.io/kubara-io/catalogs/general:2.3.0
    services:
      cert-manager:
        status: enabled
```

---

### 3. GitOps Extensions (Sveltos add-ons + Argo CD Agent)

This is **NOT** part of the present ADR but the proposed structure would allow for future additions like extensions/add-ons
by easily adapting/adding new fields like shown below.

```yaml
gitops:
  engine: argocd
  selfManaged: enabled
  repo:
    authMode: https
    git:
      configs:
        url: https://github.com/my-org/platform-configs.git
        targetRevision: main
      components:
        url: https://github.com/my-org/platform-components.git
        targetRevision: main
  extensions:
    # Sveltos matches cluster labels to install add-on profiles
    - name: sveltos
      config:
        syncMode: ContinuousWithDriftDetection
    # Agent connects edge spokes back to the hub
    - name: argocd-agent
      config:
        mode: managed

hub:
  name: management-hub
  stage: prod
  dnsName: hub.example.com
  catalogs:
    - oci://ghcr.io/kubara-io/catalogs/general:2.3.0
  services:
    cert-manager:
      status: enabled
    traefik:
      status: enabled

spokes:
  - name: edge-spoke-factory-1
    stage: prod
    dnsName: edge-f1.internal.example.com
    catalogs:
      - oci://ghcr.io/kubara-io/catalogs/general:2.3.0
    services:
      cert-manager:
        status: enabled
```


---

## Flux v2 Implementation Notes (MVP Decisions)

- **Bootstrap mechanism (`flux2` Helm Chart):** Uses the CNCF/Apache-2.0 `fluxcd-community/flux2` umbrella chart in `catalogs/bootstrap` so Flux CRDs and controllers install in the same single-pass `kubara bootstrap` pipeline as Argo CD (no 2-phase operator wait loop, no AGPL-3.0 licensing dependency). Workload manifests (`GitRepository`, `Kustomization`, `HelmRelease`) remain portable if `flux-operator` is adopted later.
- **Self-managed reconciliation (`selfManaged: enabled`):** `kubara bootstrap` installs the Flux controllers, `GitRepository/platform-configs`, and a root `Kustomization` (`<hub>-flux-manifests`, `prune: true`) syncing `platform-configs/<hub>/helm/flux/manifests/` from Git. New services, spokes, and `values-*.yaml` changes reconcile via `kubara generate --helm && git push` without re-running `kubara bootstrap`.
- **Cross-repository values layering:** Each cluster renders a `kustomization.yaml` (`configMapGenerator`) consumed by `HelmRelease.spec.valuesFrom`. `kubara generate` discovers existing `values-*.yaml` files automatically; after adding a *new* `values-*.yaml` file, run `kubara generate --helm` once.
- **Namespace ownership & spoke `storageNamespace`:** Hub `HelmRelease`s store Helm release state in `storageNamespace: flux-system` and spoke `HelmRelease`s use `storageNamespace: default` (since passive spokes do not run `flux-system`), with `install.createNamespace: true` to support charts with `pre-install` hooks (e.g., `kyverno`, `velero`).
- **Spoke credentials:** `cluster-credential-rotator` automatically switches to `--flux-enabled` and projects rotating `<spoke>-kubeconfig` secrets (key `value`) into `flux-system`.
- **Repository authentication secrets (`flux-system`):** `kubara bootstrap` creates `git-repo-auth` and (when `gitops.helmRepo.url` is configured) `helm-charts-repository` in `flux-system`, creating empty secrets for public HTTPS/Helm repositories so `secretRef` stays consistent across public and private setups. For SSH URLs, `GITOPS_SSH_KNOWN_HOSTS` or `GITOPS_SSH_KNOWN_HOSTS_PATH` is required because Flux `source-controller` enforces SSH host key verification (`known_hosts`); kubara intentionally requires explicit `known_hosts` instead of embedding static provider host keys in the CLI binary to avoid stale keys on provider rotations, avoid blind TOFU scanning, and treat public and private Git hosts uniformly.
- **Bootstrap engine dispatch (MVP scope):** While application manifests and Helm charts stay in the catalog, engine-specific bootstrap plumbing (namespaces `argocd`/`flux-system`, secret formats, controller readiness checks, and completion messages) remains a small explicit dispatch in Go for the two MVP engines. Moving this into catalog metadata (Goal 5) is deferred until a third engine is added.
- **Flux UI (`Headlamp` instead of `Capacitor`):** In-cluster Capacitor (`ghcr.io/gimlet-io/capacitor`, last release `v0.4.8`) is no longer actively maintained and is incompatible with Flux v2.10 (`v1beta2`/`v2beta1` APIs removed; Capacitor Next pivoted to a local desktop CLI client). Kubara therefore provides CNCF **Headlamp** with the official `@headlamp-k8s/flux` plugin (Apache-2.0) as an independent `general` catalog service in namespace `headlamp` (keeping `flux-system` strictly controller-only).

---

## Outcomes

- **Good.** Top-level `gitops:` matches how kubara works: one control plane on the hub cluster.
- **Good.** Removes duplicate repository URLs and credentials across spokes.
- **Good.** Supports multiple engines and is cleanly extensible in the future.
