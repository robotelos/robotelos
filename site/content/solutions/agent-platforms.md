---
title: "Internal enterprise agent platforms"
description: "Teams deploy and operate agents across environments while sharing platform capabilities and governance."
weight: 5
type: solutions
params:
  tag: "Enterprise agent platforms"
  headline: "One infrastructure foundation for every team."
  mascot: "architect"
  card: "Shared infrastructure to build, ship and govern agents across teams."
  illustration: "story-enterprise-platform"
  alt: "Several teams shipping agents through one control plane to fleets in different environments"
problem:
  title: "Every team builds its own agent stack"
  paragraphs:
    - "Without a shared foundation, each team picks its own runtime, its own way to store conversations and its own deployment script. Security reviews start from zero every time, and nobody can say which version of which agent runs where."
    - "A platform team needs one way to describe agents, promote them between environments and see what actually runs, without forcing every team onto one cluster."
scenario:
  title: "From draft to production across teams"
  steps:
    - who: "Product team"
      text: "Describes an agent in a file, keeps it in Git and applies it. Applying the same file twice changes nothing."
    - who: "Platform team"
      text: "Publishes an immutable version, rolls it out to dev, records an evaluation and promotes it to production with a canary."
    - who: "Fleet Agents"
      text: "Each environment's Fleet Agent pulls the desired state, verifies the release digest and reports what it applied."
    - who: "Security"
      text: "Account-scoped data is enforced by row-level security, and every change carries who made it."
fit:
  yes:
    - "Several teams ship agents and a platform team must know which version runs where."
    - "Agents run in more than one cluster, region or site behind a firewall."
    - "Security wants account-scoped data and a record of who changed what."
  no:
    - "One team runs one agent in one place. A single runtime may be enough."
capabilities:
  - name: "Declarative resources"
    text: "Agent, AgentRelease, AgentRollout, Evaluation and Environment applied with robotelos apply."
    maturity: declarative-resources
  - name: "Fleet reconciliation"
    text: "Desired state per fleet, digest verification and observed status."
    maturity: fleet-sync
  - name: "Tenant isolation"
    text: "Accounts isolated in PostgreSQL with row-level security."
    maturity: tenant-isolation
  - name: "Observability"
    text: "OpenTelemetry spans and metrics for runs, operations and model calls."
    maturity: opentelemetry
  - name: "Serving released versions"
    text: "Gateways and engines admit conversations to the pinned release."
    maturity: serve-releases
architecture:
  text: "The control plane holds definitions and desired state in its own database. Each data plane holds conversations and execution in another. Fleet Agents connect the two by pulling, never by being pushed to."
  links:
    - { label: "Agents and environments", url: "docs/concepts/agents-and-environments/" }
    - { label: "Fleet", url: "docs/concepts/fleets/" }
    - { label: "Release gradually", url: "docs/operate/release-gradually/" }
next:
  label: "Ship an agent"
  url: "docs/operate/ship-an-agent/"
  text: "Take one agent from a draft to production with the robotelos command."
related: [agentic-automation, customer-service]
---
