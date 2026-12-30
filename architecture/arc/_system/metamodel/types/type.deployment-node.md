---
type: metamodel
construct: type
name: deployment-node
aliases: [type-deployment-node, DN]
prefix: DN
folder: wiki/deployment-nodes
label: Deployment node
translations: {de: Infrastrukturelement}
lifecycle: content
fields:
  - {name: stereotype, kind: enum, values: [environment, host, container, service], doc: "environment = a place that groups nodes and runs nothing itself: a cloud account, data centre, network zone, or a stage such as production or test; host = a machine with its own operating system: a physical server, VM, cloud instance, phone; container = an execution environment on a host that runs building blocks: a Docker container, Kubernetes pod, JVM or application server, browser; service = infrastructure that someone else runs for you: a managed database, object store, hosted identity provider. Unlike an external interface, a service belongs to your own deployment"}
  - {name: parent, kind: link, relation: parent, doc: "the enclosing node; empty = infrastructure level 1"}
  - {name: hosts, kind: link-list, relation: hosts, doc: "the building blocks deployed on this node"}
  - {name: connects, kind: structured-list, relation: connects, doc: "{to, protocol?, note?}: channels to other nodes or external interfaces"}
  - {name: technology, kind: scalar, doc: "optional: product and version as the operators name them, e.g. PostgreSQL 16; sizing goes in the body"}
  - {name: decisions, kind: link-list, relation: shaped-by, doc: "the decision records behind this node; they name the requirements in their own drivers"}
  - {name: state, kind: enum, values: [outdated, current, planned, target], doc: "outdated = historical, no longer in use; current = in use today; planned = decided, not built yet; target = the intended end state; empty = target"}
  - {name: superseded-by, kind: link, relation: superseded-by, doc: "on a replaced page: its successor"}
anchors: [arc42]
---

# Type: deployment node

arc42 section 7: one element of the technical infrastructure — environment,
host, container or service. Levels via [[relation.parent]], the mapping of software
to infrastructure via [[relation.hosts]], channels via [[relation.connects]]. The
deployment diagram is a [[projection.deployment-diagram|projection]]: one picture of
all states, each marked. Neighbour systems stay [[type.external-interface]]
pages.

A node names no requirements directly. Why it exists runs through
`decisions:`: the decision record names the requirements in its own
`drivers:` ([[relation.drivers]]). The deployment view documents the
infrastructure; requirements never produce nodes, and systems42 is no
deployment manager.

## Writing a page

- Title: the node's name as the operators say it, e.g. "Production web server".

The deployment diagram is projected from `parent:`, `hosts:` and `connects:` — never draw it here.

- `hosts:` `[[BB-...]]` deployed here
- `connects:` - {to: "`[[DN-...]]`", protocol: "HTTPS", note: "optional"} (also `[[EIF-...]]`)
- `decisions:` `[[DR-...]]` behind this node; they name the requirements
- `state:` outdated | current | planned | target; empty = target
- `stereotype:` environment (groups nodes, runs nothing) | host (a machine with an OS) | container (runs building blocks on a host) | service (infrastructure someone else runs for you)
- `parent:` `[[DN-...]]` the enclosing node; empty = level 1
- `technology:` optional: product and version, e.g. PostgreSQL 16; sizing goes in the body
- `superseded-by:` `[[DN-...]]` on a replaced page: its successor
