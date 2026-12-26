---
id: CON-008
type: constraint
title: "Native telephony does not require WebRTC"
status: draft
created: 2026-12-12
updated: 2026-12-12
sources: ["[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]"]
related: []
tags: [constraint]
category: technical
---

# Native telephony does not require WebRTC

**Constraint.** Native telephone media shall not require a LiveKit server, WebRTC or ICE. Existing LiveKit WebRTC channels remain supported. Robotelos may reuse permissively licensed LiveKit and Pion libraries; mixing/transcoding may be provided by external MRFs.

**Rationale / origin.** [Epic #449](https://github.com/robotelos/robotelos/issues/449), [[CON-002-open-source-under-apache-2-0]].

**Impact.** Separate call control, media control and media transport. Lab services are external and have separate license obligations.
