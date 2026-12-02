# Content story diagrams

Use the new SVGs to support outcome-first storytelling. Do not add all diagrams to the homepage. The previous technical illustrations remain available. All story diagrams are conceptual, editable SVGs in light and dark variants.

| Diagram family | Placement | Audience / message |
|---|---|---|
| story-fragmentation | Homepage, Why Robotelos | Everyone: reduce duplicated infrastructure glue |
| story-build-run-connect-operate | Homepage / Platform | Developers and operators: four activities, one platform |
| story-audience-journeys | Internal planning only | Coding agent: persona-specific paths and conversion goals |
| story-customer-journey | Solutions / Customer service | Product owners: continuous service context and approvals |
| story-persistent-assistant | Solutions / AI assistants | Developers: multiple persistent goals beyond a turn |
| story-voice-multimodal | Solutions / Voice | Architects: separate latency-sensitive media from durable work |
| story-enterprise-platform | Solutions / Enterprise platforms | Platform engineers: central management and local fleets |
| story-open-ecosystem | Ecosystem | Architects: distinct interfaces and vendor choice |
| story-agentic-automation | Solutions / Automation | Developers: durable work, approval and safe recovery |

## Implementation guidance

- On the homepage use the fragmentation and four-activity illustrations, plus the existing flagship multi-client demonstration and technical platform diagram as appropriate.
- On solution pages use the corresponding story diagram with a short scenario, relevant capability links and a working example if available.
- Use the existing detailed fleet and reconciliation diagrams on the architecture page. The simplified enterprise illustration is not a replacement.
- Use the audience journey graphic internally; it is not visitor-facing marketing.
- In Hugo, use picture elements or a theme-aware asset helper. For narrow screens, rebuild labels and nodes as stacked HTML/SVG if a full-width diagram becomes too small. Provide alt text and a text equivalent.
- All scenarios depict intended behavior. Verify support, security and recovery semantics against the implementation. Do not imply customer deployments, verified protocol support, CNCF endorsement or guaranteed outcomes.
- For any additional diagrams, follow DIAGRAM-DESIGN.md and preserve the semantic color mapping.
