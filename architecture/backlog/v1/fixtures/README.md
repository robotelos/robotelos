<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Issue trace fixture provenance

[`issue-trace-592-779-791.json`](issue-trace-592-779-791.json) is a deterministic reviewed-mapping fixture. It is not a cache of current GitHub state and its `state` fields must not be used as live status.

- Issue #592's traceability table names GOAL-021 and GOAL-025, FR-148–150, QR-053, and SOL-016. The fixture selects FR-148 and FR-149 for the electricity research journey.
- Issue #779 names #592 as its parent epic and the shared research/offer discovery prerequisite. Issue #791 names #592 as its parent epic and PA-J12 in its title. Their bodies do not contain managed trace blocks.
- Issue #794's acceptance mapping identifies #791 with FR-148/149, QR-053 and PA-J12. Those typed edges are marked `traceSource: reviewed_mapping`, rather than representing them as live managed-block data.
- GitHub currently returns no native parent for #779 or #791. Their fixture parent edges are marked `parentRelation: synthetic_fixture` to exercise the documented fallback projection without claiming that the live native relation exists.
- Every state is synthetic (`stateSource: synthetic_fixture` and the `fixture:synthetic-state` label): #592 open, #779 closed, #791 open. Separate tests simulate open → closed → reopened transitions.

The fixture intentionally contains only normalized public fields, body digests and typed mappings. It has no raw issue body, comments, credentials, or current-state claim.
