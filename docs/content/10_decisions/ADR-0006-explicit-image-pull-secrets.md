| status       | date       | decision-makers | consulted   | informed |
|:-------------|:-----------|:----------------|:------------|:---------|
| **accepted** | 2026-12-02 | kubara-Team     | kubara-Team | -        |

# Explicit Image Pull Secret Configuration and Resolution

## Context and Problem Statement

Previously, image pull secrets in `kubara` relied on an implicit `"image-pull-secret"` default when omitted and a magic empty string (`imagePullSecretName: ""`) to disable them. That created several ergonomics problems:

- Reading `config.yaml` did not make it obvious whether a cluster used a pull secret, which secret name was active, or whether a fallback applied.
- Disabling pull secrets required setting a non-obvious sentinel (`""`) and leaving `DOCKERCONFIG_BASE64` empty.
- Per-cluster configuration had no platform-wide default mechanism, making multi-cluster setups repetitive while still hiding fallback behavior across Go code and catalog templates.
- Only a single secret name string could be represented, leaving no clean path toward multiple pull secrets matching Kubernetes `pod.spec.imagePullSecrets`.
- `kubara bootstrap` silently skipped secret creation or validated `DOCKERCONFIG_BASE64` inconsistently when configuration and environment variables disagreed.

## Decision Drivers

- Make it explicit and obvious in `config.yaml` and during bootstrap which image pull secret(s) apply to each cluster and whether they come from a platform default, a cluster override, or are disabled.
- Eliminate magic empty strings and hidden `"image-pull-secret"` fallbacks (opt-in by default).
- Support a platform-level default with explicit per-cluster `inherit`, `disable`, and `override` modes.
- Future-proof the schema for multiple pull secrets using Kubernetes-idiomatic `{ name: ... }` objects.
- Keep catalog templates simple by passing only the resolved list of secrets, never raw mode/fallback metadata.

## Considered Options

- **Option 1**: Keep a flat nullable `imagePullSecretName` string per cluster with `""` as the disable sentinel and implicit `"image-pull-secret"` fallback.
- **Option 2**: Use a plain list of secret names (`[]` to opt out) at platform and cluster levels.
- **Option 3**: Structured `spec.defaultImagePullSecrets` (`enabled` + `secrets`) and per-cluster `imagePullSecrets` (`mode: inherit|disable|override` + `secrets`), opt-in by default, with single-source-of-truth resolution in `kubara`.

## Decision Outcome

Chosen option: **Option 3**, because it eliminates magic sentinels, makes inheritance/disable/override states self-documenting, enforces invalid combinations via CRD validation, and keeps catalog templates decoupled from fallback logic.

### Configuration Schema (`PlatformSetup` / `config.yaml`)

```yaml
spec:
  defaultImagePullSecrets:          # optional; omitted behaves as enabled: false
    enabled: false                  # default: false
    secrets:                        # required (minItems: 1) when enabled: true; forbidden when enabled: false
      - name: corp-registry         # unique by name, DNS-1123 subdomain (max 253 chars)

  clusters:
    - name: hub
      imagePullSecrets:             # optional; omitted behaves as mode: inherit
        mode: inherit               # inherit | disable | override (default: inherit)
    - name: spoke-public
      imagePullSecrets:
        mode: disable
    - name: spoke-private
      imagePullSecrets:
        mode: override
        secrets:                    # required (minItems: 1) when mode: override; forbidden otherwise
          - name: spoke-registry
```

- Secret entries are objects `{ name: string }` matching Kubernetes `pod.spec.imagePullSecrets` (`LocalObjectReference`), with unique `name` enforcement (`listType=map`, `listMapKey=name`), `minItems: 1` when present, no `maxItems` cap, and DNS-1123 subdomain validation.
- CRD CEL validation rejects invalid combinations (`enabled: true` without `secrets`, `enabled: false` with `secrets`, `mode: override` without `secrets`, `mode: inherit|disable` with `secrets`).
- `kubara init` scaffolds `spec.defaultImagePullSecrets: { enabled: false }` and `imagePullSecrets: { mode: inherit }` on the hub cluster; `kubara cluster add` scaffolds `imagePullSecrets: { mode: inherit }` on new spoke clusters. Both fields remain optional in user-edited configs.

### Resolution Semantics

A single resolver in `internal/config` determines effective secrets for every cluster:

| Cluster `imagePullSecrets.mode` | `spec.defaultImagePullSecrets` | Resolved `secrets` | Resolution source |
|---|---|---|---|
| omitted / `inherit` | `enabled: true` | `defaultImagePullSecrets.secrets` | inherited from platform default |
| omitted / `inherit` | omitted / `enabled: false` | `[]` | disabled (inherited from platform default) |
| `disable` | any | `[]` | disabled on cluster |
| `override` | any | `cluster.imagePullSecrets.secrets` | overridden on cluster |

### Template Context Contract (`kubara generate` and `ClusterSecretStore`)

- `.cluster.imagePullSecrets` and each `.spokes[i].imagePullSecrets` expose **only the resolved list** of `{ "name": "..." }` objects (always a non-nil array, `[]` when disabled).
- Templates do not inspect `mode` or `defaultImagePullSecrets` and never implement fallback logic.

### Bootstrap Behavior (`kubara bootstrap`)

Bootstrap pull secret creation remains hub-only (plus local OpenBao seeding in `--local` mode); spoke clusters manage pull secrets via GitOps / External Secrets Operator.

During hub bootstrap, `kubara` logs at info level which image pull secret(s) are active for the cluster and their source (inherited from platform default, overridden on cluster, or disabled):

- **0 resolved secrets (disabled)**: If `DOCKERCONFIG_BASE64` is set, log a warning and ignore it (skip base64 validation). Do not create the Kubernetes secret or local OpenBao entry.
- **1 resolved secret**:
  - If `DOCKERCONFIG_BASE64` is set: validate base64, create the secret with that exact name in `argocd` (and seed local OpenBao in `--local` mode).
  - If `DOCKERCONFIG_BASE64` is unset: log a warning and skip Kubernetes secret creation (assuming externally/ESO-managed).
- **>1 resolved secrets**: Log a warning that `DOCKERCONFIG_BASE64` only supports seeding a single secret, ignore `DOCKERCONFIG_BASE64` (skip validation), and skip Kubernetes secret / local OpenBao creation so secrets can be managed externally or via ESO.

### Consequences

* **Good**, because every cluster's effective image pull secret(s) and override state are explicit in `config.yaml` and logged clearly during bootstrap.
* **Good**, because magic `""` sentinels and hidden `"image-pull-secret"` defaults are eliminated.
* **Good**, because invalid configurations are caught at CRD validation time via CEL rules and unique list keys.
* **Good**, because catalog templates receive a clean, Kubernetes-native list with zero fallback logic.
* **Bad**, because setups that previously relied on the implicit `"image-pull-secret"` default must now opt in explicitly in `config.yaml`.
* **Bad**, because `DOCKERCONFIG_BASE64` only seeds a single hub bootstrap secret; multi-secret configurations rely on External Secrets Operator or manual secret creation.

### Confirmation

- Unit and CRD validation tests in `src/internal/config/` verify schema rules, CEL constraints, duplicate-name rejection, DNS-1123 validation, scaffolding defaults, and resolution across all modes.
- Template context tests in `src/internal/cmd/generate/` verify `.cluster.imagePullSecrets` and `.spokes[].imagePullSecrets` expose only resolved non-nil arrays.
- Bootstrap and credential tests in `src/internal/cmd/bootstrap/` verify `DOCKERCONFIG_BASE64` validation, secret creation, local OpenBao seeding gating, and warning/info behavior across 0, 1, and >1 resolved secrets.
