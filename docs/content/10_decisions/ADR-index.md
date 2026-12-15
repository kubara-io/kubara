# ADR Index

This page provides an overview of all Architecture Decision Records (ADRs) in **kubara**.

**Location of ADR files:** `docs/content/10_decisions/`

## Overview

| ADR                                                                        | Title                                                                | Status   |
| -------------------------------------------------------------------------- | -------------------------------------------------------------------- | -------- |
| [ADR-0001](ADR-0001-replace-deprecated-nginx-ingress.md)                   | Replace Deprecated Nginx Ingress                                     | accepted |
| [ADR-0002](ADR-0002-declarative-service-catalogs.md)                       | Declarative Service Catalogs With ServiceDefinition                  | accepted |
| [ADR-0003](ADR-0003-versioned-per-cluster-catalogs.md)                     | Versioned Per-Cluster Catalog                                        | accepted |
| [ADR-0004](ADR-0004-integrate-libkubara-and-crd-configuration.md)          | Integrate libkubara and Declarative CRD-Based Platform Configuration | accepted |
| [ADR-0005](ADR-0005-improve-env-var-handling.md)                           | Improve Environment Variable Handling                                | accepted |
| [ADR-0006](ADR-0006-generic-gitops-engine.md)                              | Generic GitOps Engine Integration                                    | accepted |
| [ADR-0007](ADR-0007-automated-spoke-onboarding-and-credential-rotation.md) | Automated Spoke Onboarding and Credential Rotation                   | accepted |

!!! info
    Add new ADRs to this table once created (or generate this page automatically via CI.)

## Status values

- `proposed` – under discussion
- `accepted` – approved decision
- `active` – currently being implemented (optional)
- `superseded` – replaced by a newer ADR
- `deprecated` – no longer valid but kept for traceability
