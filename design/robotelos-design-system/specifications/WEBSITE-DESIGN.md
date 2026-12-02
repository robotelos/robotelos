# Website creative brief

Implement a developer-first infrastructure website with a midnight hero and spacious light editorial sections. Do not repeat market research. Use the design tokens, logos and original vectors in this package. See index.html for the visual direction; it is a reference, not the production website.

## Navigation
Platform · Solutions · Developers · Ecosystem · Community · Enterprise · GitHub · Get Started. Start with homepage and essential documentation; do not build empty pages. Keep commercial navigation separable for potential CNCF alignment.

## Copy and visual sequence
| Section | Headline | Supporting copy / visual |
|---|---|---|
| Hero | Durable agents. Connected experiences. | The distributed infrastructure for building, running and connecting AI agents across applications, protocols and environments. Get Started / View on GitHub. Use the labeled modular platform illustration or platform architecture. Render SVGs with text at a readable width; on small screens use a responsive reflow or a zoomable illustration. |
| Platform | Everything your agents need to run in the real world. | Runtime — execute reliably. Connect — interact everywhere. Orchestrate — turn intent into outcomes. Control — operate with confidence. Show data and control planes. |
| Signature demo | Start anywhere. Continue everywhere. | Show shared state, device handoff, approval, disconnection and worker recovery. Label simulation until real runtime integration is verified. |
| Durability | Your agents should outlive their processes. | Separate logical execution from process and connection lifetimes; illustrate recovery from committed state. |
| Orchestration | From instructions to outcomes. | Persistent goals, hierarchical tasks and composable capabilities. Use AI where intelligence is needed. Use software where decisions can be made deterministically. |
| Deployment | Define once. Run anywhere. | One declarative control plane coordinates fleet-side agents that reconcile desired state locally. Runtime workers execute agents; the Fleet Agent is a management component, not an AI agent. Use distributed-fleets and fleet-reconciliation illustrations. Verify actual deployment targets and reconciliation contracts. |
| Ecosystem | Connect without lock-in. | Categorize verified model, tool, interaction and agent protocols; label roadmap separately. |
| Quickstart | Your first durable agent starts here. | CLI, YAML and SDK tabs using only tested repository examples. |
| Community | Built in the open. Built together. | Contribution, governance, roadmap and verified source links. |
| Enterprise | Open source at the core. | Proposed advanced governance, operations and support; no invented pricing or availability. |

## Implementation
Use existing frontend conventions, independent marketing deployment, responsive layout, static generation where practical. Use SVGs directly or convert to reusable React components for animation and interaction. Preserve titles and descriptions; namespace IDs when inlining. Use accessible controls and reduced motion. Keep website copy grounded in code and distinguish target architecture from available features. Do not imply CNCF membership. Prioritize homepage, signature demo and architecture; then documentation, community, and enterprise. Review rendered desktop/mobile pages and test links, keyboard operation, contrast and performance.
