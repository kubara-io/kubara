| status       | date       | decision-makers | consulted   | informed |
|:-------------|:-----------|:----------------|:------------|:---------|
| **accepted** | 2026-12-14 | kubara-Team     | kubara-Team | -        |

# Automated Spoke Onboarding and Credential Rotation

## Context and Problem Statement

Onboarding a spoke cluster in kubara previously relied on manual steps and long-lived static credentials stored in an external secret manager:

- Operators had to extract the kubeconfig for a spoke (usually an admin kubeconfig with static client certificates or a long-lived token) and upload it to Vault or a Secret Manager at a hardcoded path: `<hub-name>/<hub-stage>/argocd/<spoke-name>-<spoke-stage>`, under the key `kubeconfig`.
- The Argo CD chart on the hub rendered static `ExternalSecret` manifests to pull that kubeconfig into an Argo CD cluster secret.
- Those credentials never rotated on their own. Replacing an expired or leaked kubeconfig meant manually updating the secret backend.
- The credential flow was tied to Argo CD's `ExternalSecret` templates, which clashed with our goal of supporting multiple GitOps engines such as Flux (`ADR-0006`).
- Removing a spoke from `config.yaml` did not provide an engine-agnostic way to tear down its credentials on the hub.

How can kubara onboard spoke clusters with a single CLI command, eliminate long-lived static kubeconfigs, rotate credentials automatically and stay independent of any single GitOps engine?

## Decision Drivers

* Eliminate long-lived admin kubeconfigs on the hub and in external secret managers.
* Automate spoke onboarding and recovery through one CLI command (`kubara bootstrap <spoke-name>`).
* Rotate short-lived spoke credentials automatically using Kubernetes-native APIs, without requiring an external secret backend for cluster access.
* Store spoke credentials in a GitOps-engine-agnostic format on the hub and project them to Argo CD, Flux or future engines.
* Drive spoke registration, label synchronization and decommissioning declaratively from Git.
* Keep the previous `external-secrets` mode available as an explicit fallback for existing setups.
* Limit hub permissions to namespace-scoped RBAC with hardened container defaults.

## Considered Options

* Keep static kubeconfigs synced via External Secrets Operator
* Hub-side `cluster-credential-rotator` CronJob with short-lived TokenRequest rotation and CLI spoke bootstrap
* Outbound-only spoke agents (Argo CD Agent) or fleet controllers (Project Sveltos)

## Decision Outcome

Chosen option: "**Hub-side `cluster-credential-rotator` CronJob with short-lived TokenRequest rotation and CLI spoke bootstrap**", because it removes long-lived kubeconfigs, automates spoke onboarding with a single command, supports both Argo CD and Flux projections and fits kubara's hub-and-spoke GitOps model without requiring extra infrastructure on every spoke.

### Architecture and workflow

1. **Configuration provider toggle.** `spec.gitops.clusterSecrets.provider` in `config.yaml` defaults to `auto-rotator`. Users who still want static `ExternalSecret` manifests can set `provider: external-secrets`.

2. **Declarative spoke registration.** `kubara generate` writes spoke entries and their service labels into the hub's `cluster-credential-rotator` values file. The `cluster-credential-rotator` Helm chart (deployed in `kubara-system`) creates one authoritative `ConfigMap` named `<spoke-name>-config` per spoke, labeled with `kubara.io/cluster-name: <spoke-name>` and the spoke's service statuses.

3. **One-command spoke onboarding.** Running `kubara bootstrap <spoke-name> --initial-kubeconfig <path>` (with `KUBECONFIG` or `--kubeconfig` pointing at the hub, and an optional `--with-es-css-file` flag) performs three steps:
   - Connects to the spoke with `--initial-kubeconfig`, applies and waits for `bootstrap-crds`, and applies the `ClusterSecretStore` if provided.
   - Connects to the hub, ensures `kubara-system` exists, and creates or resets `<spoke-name>-cluster-secret` (type `kubara.io/cluster-credentials`) with only the `bootstrapKubeconfig` key. Re-running the command with a fresh `--initial-kubeconfig` resets the secret and restarts onboarding for recovery.
   - Polls `<spoke-name>-cluster-secret` until `kubara.io/rotation-status` is `ready`, or returns the error recorded in `kubara.io/rotation-error`.

4. **Scheduled reconciliation and rotation.** The `cluster-credential-rotator` CronJob runs `/kubara cluster rotate-credentials` every 3 minutes (`concurrencyPolicy: Forbid`, non-root UID/GID `65532`, read-only root filesystem, all Linux capabilities dropped). On each run, it lists all `kubara.io/cluster-credentials` secrets in `kubara-system`:
   - **Initial onboarding.** If no rotated `kubeconfig` exists yet, the rotator connects to the spoke using `bootstrapKubeconfig`, creates the `kubara-agent` ServiceAccount in `kubara-system` with a `ClusterRoleBinding` (defaulting to `cluster-admin`, configurable via `agent.clusterRoleName`), and mints a short-lived bearer token via the Kubernetes `TokenRequest` API. After validating connectivity against the spoke's `kube-system` namespace, it writes the engine-agnostic credentials (`name`, `server`, `kubeconfig`, `token`, `caData`, `insecure`) to `<spoke-name>-cluster-secret` and removes `bootstrapKubeconfig`. The initial admin kubeconfig is never retained on the hub.
   - **Continuous rotation.** When a token's remaining lifetime falls to or below `refreshBefore` (chart defaults: `3h` token duration, `1h` refresh threshold; CLI defaults: `1h` and `15m`), the rotator connects to the spoke using the current `kubara-agent` kubeconfig, mints a replacement token via `TokenRequest`, validates it, and updates the hub secret. If the current credential is already invalid or expired, rotation fails and marks the secret `failed` so an operator can re-onboard explicitly.
   - **GitOps target projection.** The rotator copies the spoke's labels from `<spoke-name>-config` and projects the credentials into enabled target namespaces:
     - Argo CD (`--argo-enabled`): `<spoke-name>-cluster-secret` in `argocd` with `argocd.argoproj.io/secret-type: cluster` and a JSON `config` payload.
     - Flux (`--flux-enabled`): `<spoke-name>-kubeconfig` in `flux-system` with the kubeconfig stored under `value`.
     - Existing target secrets that lack `kubara.io/cluster-credential-managed-by: cluster-credential-rotator` are never overwritten or deleted.
   - **Declarative decommissioning.** When a spoke is removed from `config.yaml` and GitOps prunes `<spoke-name>-config` from `kubara-system`, the next CronJob run deletes the managed Argo CD and Flux target secrets along with `<spoke-name>-cluster-secret`.

5. **Namespace-scoped hub RBAC.** The `cluster-credential-rotator` ServiceAccount receives only namespace-scoped `Role` and `RoleBinding` resources: `secrets` (`get`, `list`, `update`, `patch`, `delete`) and `configmaps` (`get`) in `kubara-system`, plus `secrets` (`get`, `create`, `update`, `patch`, `delete`) in each enabled target namespace (`argocd`, `flux-system`). It requires no hub-wide `ClusterRole`.

### Consequences

* **Good**, because long-lived admin kubeconfigs are no longer stored on the hub or in external secret managers. `bootstrapKubeconfig` is wiped as soon as the first `kubara-agent` token is validated.
* **Good**, because spoke onboarding, CRD installation, `ClusterSecretStore` setup, and credential recovery all run through a single `kubara bootstrap` command.
* **Good**, because the hub secret is GitOps-engine-agnostic and projects cleanly to both Argo CD and Flux, matching `ADR-0006`.
* **Good**, because removing a spoke from Git automatically removes its hub-side cluster credentials on the next rotation cycle.
* **Good**, because existing installations can keep using `spec.gitops.clusterSecrets.provider: external-secrets` without forced migration.
* **Bad**, because the hub cluster must still reach every spoke's Kubernetes API server directly. Air-gapped or strictly outbound-only spokes cannot use this flow.
* **Bad**, because an extended hub outage or CronJob failure longer than `token.duration` causes the `kubara-agent` token to expire, requiring an operator to re-run `kubara bootstrap --initial-kubeconfig`.
* **Bad**, because the `kubara-agent` ServiceAccount on the spoke defaults to `cluster-admin` unless narrowed via `agent.clusterRoleName`.
* **Bad**, because decommissioning only deletes secrets on the hub and leaves the `kubara-agent` ServiceAccount and `ClusterRoleBinding` on the spoke cluster.

### Confirmation

Compliance is verified through:

* Unit tests in `src/internal/spoke/spoke_test.go` covering initial onboarding, `TokenRequest` minting, `bootstrapKubeconfig` removal, Argo CD target projection, and decommissioning when `<spoke-name>-config` is deleted.
* Configuration schema and default tests in `src/internal/config/` validating `clusterSecrets.provider` (`auto-rotator` and `external-secrets`).
* Helm chart linting and CI values in `catalogs/bootstrap/platform-components/helm/cluster-credential-rotator/ci/ci-values.yaml`.
* End-to-end onboarding documentation and sequence diagram in `docs/content/4_building_your_platform/add_spoke_cluster.md`.

---

## Pros and Cons of the Options

### Keep static kubeconfigs synced via External Secrets Operator

Operators store spoke kubeconfigs manually in Vault or a Secret Manager, and Argo CD renders `ExternalSecret` objects to sync them into cluster secrets.

* **Good**, because no new component needs to run on the hub cluster.
* **Good**, because it already works for teams with external kubeconfig lifecycle automation.
* **Bad**, because it stores long-lived admin credentials in a secret backend with no built-in rotation.
* **Bad**, because onboarding requires manual secret uploads at hardcoded paths plus manual CRD installation on the spoke.
* **Bad**, because secret rendering is tied to Argo CD chart templates rather than an engine-agnostic credential store.

### Hub-side `cluster-credential-rotator` CronJob with short-lived TokenRequest rotation and CLI spoke bootstrap

The `kubara` CLI prepares the spoke and seeds a one-time bootstrap secret on the hub. A CronJob running `/kubara cluster rotate-credentials` provisions `kubara-agent`, rotates short-lived `TokenRequest` bearer tokens, projects secrets to enabled GitOps engines, and prunes credentials when the spoke's ConfigMap disappears.

* **Good**, because short-lived tokens rotate automatically using standard Kubernetes APIs with no external secret manager dependency.
* **Good**, because the rotator binary is the existing `kubara` container image, avoiding a separate controller codebase or custom CRDs.
* **Good**, because credential storage in `kubara-system` is decoupled from Argo CD and Flux secret formats.
* **Good**, because a CronJob consumes resources only during short periodic runs and uses namespace-scoped RBAC.
* **Neutral**, because onboarding waits up to one CronJob interval (default 3 minutes) for initial pickup.
* **Bad**, because the hub still needs direct network access to spoke API servers.
* **Bad**, because missed rotations past `token.duration` require manual re-onboarding.

### Outbound-only spoke agents (Argo CD Agent) or fleet controllers (Project Sveltos)

Spoke clusters run an agent that initiates outbound mTLS connections back to the hub, or delegate add-on management to a dedicated fleet controller.

* **Good**, because spokes behind NAT or strict firewalls do not expose their Kubernetes API server to the hub.
* **Good**, because no spoke credentials are stored on the hub at all in outbound agent mode.
* **Bad**, because Argo CD Agent couples the architecture to Argo CD and adds agent lifecycle management on every spoke.
* **Bad**, because Project Sveltos introduces another control-plane component and CRD set to operate on the hub.
* **Bad**, because it increases baseline complexity for standard cloud-hosted clusters where hub-to-spoke API access is already available.

## More Information

This ADR was written retroactively to document the design implemented in PR #709 (`feat(bootstrapping): automated spoke onboarding and credential rotator`, merged 2026-11-23) and the standalone `cluster-credential-rotator` Helm chart v1.0.0 (`catalogs/bootstrap/platform-components/helm/cluster-credential-rotator/`, released 2026-12-07).

Related resources:

* [ADR-0006: Generic GitOps Engine Integration](ADR-0006-generic-gitops-engine.md)
* [How to add a Spoke Cluster](../4_building_your_platform/add_spoke_cluster.md)
* Alternative topologies for environments without hub-to-spoke API connectivity are documented as reference setups in `platform-setup-examples` (Argo CD Agent managed mode and Project Sveltos).
