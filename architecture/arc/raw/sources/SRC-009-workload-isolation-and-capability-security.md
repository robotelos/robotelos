---
id: SRC-009
type: source
title: "Robotelos issue #389 — workload isolation and capability security"
status: ingested
created: 2026-12-11
updated: 2026-12-12
tags: [source]
source-type: ticket
origin: "https://github.com/robotelos/robotelos/issues/389"
captured: 2026-12-11
sha256: n/a
ingested-pages: ["[[FR-107-run-trusted-agent-work-in-shared-pools-without-per-user-workloads]]","[[FR-108-execute-untrusted-code-in-an-on-demand-isolated-environment]]","[[FR-109-authorize-privileged-actions-at-the-trusted-dispatch-boundary]]","[[FR-110-use-third-party-credentials-only-through-trusted-call-adapters]]","[[FR-111-enforce-disclosure-rules-on-data-from-untrusted-sources]]","[[QR-025-hostile-workloads-cannot-cross-isolation-boundaries]]","[[QR-026-idle-logical-agents-consume-no-dedicated-execution-compute]]","[[QR-027-revoked-or-stale-authority-cannot-authorize-new-effects]]","[[QR-028-security-enforcement-preserves-native-interaction-latency]]","[[QR-029-restored-environments-cannot-resurrect-expired-authority-or-duplicate-effects]]","[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]","[[FR-019-approve-the-exact-effect-before-it-happens]]","[[FR-022-deny-cross-tenant-reads-writes-replay-and-subscriptions]]","[[SOL-006-defense-in-depth-for-tenants-identity-and-credentials]]"]
---

# Robotelos issue #389 — workload isolation and capability security

Design proposal and five implementation-strategy comments in [robotelos #389](https://github.com/robotelos/robotelos/issues/389), reviewed against ADRs 0002, 0014, 0022, 0023, 0035 and the existing secrets design.

## Closing round

Not held with the owner yet. Open review questions: isolation profiles and provider selection, proposed quality measures, and dispatch-time grant/revocation and credential boundaries. The recommendations are in the linked issue and solution strategy; they are not owner decisions.

## Decisions while grilling

- The owner requested a PR for the functional and quality requirements and solution strategy. No new architecture decision is accepted by this capture.
