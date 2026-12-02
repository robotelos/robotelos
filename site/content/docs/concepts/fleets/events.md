---
title: "Fleet events"
description: "What the fleets report about your releases, as events, and how long they are kept."
weight: 6
aliases:
  - /docs/fleet/events/
---

A fleet tells the control plane how far each release got. The latest answer is the status you see in `get rollout`. The **events** are the changes of that answer over time, so that you can see when a release became Ready, when it went Degraded and what the fleet said.

```bash
robotelos get fleet-events support
```

```text
TIME                 KIND           RELEASE      GEN  PHASE            MESSAGE
2026-11-18T13:20:05  release.phase  3f2a9c1e/dev  4   Ready (+10%)
2026-11-18T13:19:58  release.phase  3f2a9c1e/dev  4   Applied (+10%)
2026-11-18T13:19:40  release.phase  3f2a9c1e/dev  3   Ready
```

An event is written when something changes, never for every report: a phase, a generation, the digest, or the split a fleet applied. A fleet that reports the same thing a thousand times leaves one event.

## What you see, and what you do not

- **Your account sees the events about its own releases.** A fleet may serve several accounts, and one account never sees another's events.
- **The events about a fleet itself** (a pool changing, a connection starting) are for the platform's administrators: `robotelos fleet events FLEET`.

## How long they are kept

Fleet events are kept for **90 days** and then deleted. They are made by machines and there are many, so they are not the audit trail. The audit trail (`get audit`) records the decisions of people (who applied, promoted or approved what) and is not deleted with them.

## Transports

Every transport records the same events. An agent that reaches the control plane over gRPC reports on a stream; one on a network that only passes HTTP/1.1 reports with calls that carry an epoch and a sequence number. Either way a late report changes nothing, a release that is no longer served disappears from what the fleet observes, and a fleet that is waiting for changes counts as alive.

## Next steps

- [Operate fleets](/docs/operate/operate-fleets/)
- [Streams](/docs/concepts/fleets/streams/)
