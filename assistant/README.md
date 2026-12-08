# Robotelos Assistant: prompt and skills

Stage 1 of porting the data-defined "Robotelos Assistant" ([ADR 0033](../docs/adr/0033-robotelos-assistant-starts-as-a-react-agent.md), story MA-ASSIST-01). The texts come from `apps/web/supabase/seed.sql` of the predecessor repository. No credential and no other data was copied.

These are files only. Nothing here creates or runs an agent.

- `prompt.md`: the system prompt (source name `robotelos-platform-agent-system-prompt`).
- `skills/<name>/`: `skill.json` (name, description, channels, modality, tool names), `instructions.md`, `examples.json`.

## Tool mapping

MCP tool names are those of `runtime/internal/mcpapi`. "Partial" means the tool exists but does less than, or works differently from, the source tool. Skills: D discovery, M model-and-prompts, B agent-builder, S skill-studio, O platform-ops (the links of the source seed).

| Source tool | Robotelos MCP tool | State | Source skills |
|---|---|---|---|
| `list-agents` | `list_agents` | covered | D B O |
| `get-agent` | `get_agent` (pins: `get_agent_draft`) | partial | D B O |
| `create-agent` | `create_agent` | covered | B |
| `update-agent` | `update_agent`, `get_agent_draft`, `update_agent_draft` | partial | B |
| `deploy-agent` | `create_agent_release` (creates a release, deploys nothing) | partial | B |
| `delete-agent` | `delete_agent` | covered | B O |
| `list-skills` | `list_skills` | covered | D B S O |
| `get-skill` | `get_skill` | covered | D S O |
| `create-skill` | `create_skill` | covered | S |
| `update-skill` | `update_skill` | covered | S |
| `delete-skill` | `delete_skill` | covered | S O |
| `list-ai-models` | `list_models` | covered | D M B |
| `create-ai-model` | `create_model` | covered | M |
| `update-ai-model` | `update_model` | covered | M |
| `delete-ai-model` | `delete_model` | covered | M O |
| `create-prompt` | `create_prompt` | covered | M |
| `get-prompt` | `get_prompt` | covered | M |
| `update-prompt` | `update_prompt` | covered | M |
| `delete-prompt` | `delete_prompt` | covered | M O |
| `list-prompt-versions` | `list_prompts`, then `list_prompt_versions` (one prompt at a time) | partial | D M B |
| `list-personalities` | `list_prompts` with `prompt_type` personality | partial | D M B |
| `list-mcp-servers` | `list_mcp_servers` | covered | D B S O |
| `create-mcp-server` | `create_mcp_server` | covered | S O |
| `delete-mcp-server` | `delete_mcp_server` | covered | S O |
| `list-mcp-tools` | `list_mcp_tools` | covered | D B S O |
| `list-personas` | `list_personas` | covered | D |
| `list-mock-users` | `list_mock_users` | covered | D |
| `list-environments` | none | missing | D B O |
| `create-environment`, `delete-environment` | none | missing | B O |
| `list-resources` | none | missing | D |
| `list-test-cases` | none | missing (tests deferred) | D |
| `get-conversation-flow` | none | missing (flows deferred) | D |
| `get-agent-analytics` | none | missing | D |
| `list-automation-tasks`, `get-automation-task`, `list-automation-runs` | none | missing (automation deferred) | D |

## Changes to the original texts

All texts:

- Tool names are the Robotelos names (`list-ai-models` is `list_models`, and so on).
- Skill names are unchanged. `fetch_skill` stays the way a skill is loaded (a planned ReAct tool, not built).

System prompt:

- "environments", "tests, and conversation flows" removed from what the assistant configures.
- "workspace state" is "account state"; "deploying" is "releasing".
- "tools attached to the agent version directly" is "the MCP servers pinned on the agent release directly".
- The paragraph "You cannot yet look up which skills and tools another agent has ... point to the agent's page" is replaced: `get_agent_draft` shows the pins of a draft.

Descriptions:

- discovery: scheduled automation tasks, test cases, analytics and the skip clauses for the predecessor skills for automation and testing removed. Personas and mock users are in the inventory list (that discovery lists them is a proposal in ADR 0033, not an owner decision).
- model-and-prompts: the clause that sends flow graph work to a predecessor skill for flow design and "attachments" removed.
- agent-builder: "deploying agent versions" is "creating agent releases"; the skip clauses for flow designer, automation and testing lab removed.
- platform-ops: "managing custom environments" removed.
- skill-studio: unchanged.

Instructions:

- discovery: analytics line, resources, environments, test cases, automation, conversation flow and the automation bullet removed; "testing lab", "flow designer" and "automation scheduler" removed from the next skills; "deploy" is "release"; `list_prompts` added in place of `list-personalities`; a bullet on personalities and prompt versions added.
- model-and-prompts: `list_prompts` in place of `list-personalities`; the same bullet added.
- agent-builder: "deploy versions" is "create releases"; `get_agent_draft`, `update_agent_draft`, `create_agent_release`, `get_agent_release`, `list_agent_releases`, `list_prompts` added; the environments line removed; a bullet on `update_agent` against `update_agent_draft` and one on personalities added; the `deploy-agent` bullet replaced by one on `create_agent_release` that says nothing is deployed; "attach by stable tool ids" is "pin on the agent with the tools it uses".
- skill-studio: tool names only.
- platform-ops: environments removed.

Examples:

- discovery: "Inspect the current conversation flow for an agent before editing it" removed.
- agent-builder: "Deploy an agent version to the dev environment" is "Create a release of an agent".
- platform-ops: "workspace" is "account"; "Create a new custom environment for testing" removed.

Prompt versions are still called versions. Agent releases are called releases, also in the tool names.

## Channels

The five source skills name `app`, `web`, `ivr`, `slack`, `github`, `gitlab`, `discord`, `whatsapp`. A new account has `app`, `web`, `phone`, `ivr` (`db/control/migrations/20261123150000_workspace_channels.sql`, function `robotelos_create_default_channels`). The files keep `app`, `web`, `ivr` and drop `slack`, `github`, `gitlab`, `discord`, `whatsapp`. `phone` is not added, because the source does not name it.

## Import

PowerShell, from the repository root, signed in with `robotelos`. The prompt and each skill are applied from files, so running the import again updates them from the files and leaves them unchanged when a file did not change.

`apply -f` has no way to read the content from another file, so the prompt file carries the text of `assistant/prompt.md` in `spec.content`. Write `assistant/prompt.yaml` like this (the content is the whole of `assistant/prompt.md`, indented under `content: |`):

```yaml
apiVersion: robotelos.io/v1
kind: Prompt
metadata:
  name: robotelos-platform-agent-system-prompt
spec:
  description: System prompt for the ROBOTELOS platform control-plane agent
  type: chat
  content: |
    <the text of assistant/prompt.md>
```

```powershell
$account = '<account-id>'
robotelos apply -f assistant/prompt.yaml --account $account

foreach ($dir in Get-ChildItem assistant/skills -Directory) {
    $skill = Get-Content (Join-Path $dir.FullName 'skill.json') -Raw -Encoding UTF8 | ConvertFrom-Json
    $spec = [ordered]@{
        description  = $skill.description
        instructions = Get-Content (Join-Path $dir.FullName 'instructions.md') -Raw -Encoding UTF8
        modality     = $skill.modality
        channels     = @($skill.channels)
    }
    $examples = Join-Path $dir.FullName 'examples.json'
    if (Test-Path $examples) { $spec.examples = @(Get-Content $examples -Raw -Encoding UTF8 | ConvertFrom-Json) }
    $doc = [ordered]@{
        apiVersion = 'robotelos.io/v1'
        kind       = 'Skill'
        metadata   = @{ name = $skill.name }
        spec       = $spec
    }
    $file = Join-Path ([IO.Path]::GetTempPath()) "$($skill.name).json"
    $doc | ConvertTo-Json -Depth 5 | Set-Content $file -Encoding UTF8
    robotelos apply -f $file --account $account
}
```

`apply -f` has no way to read the instructions from another file either, so the loop writes one file per skill with the text of `instructions.md` inside. The loop writes JSON, which is YAML, and `apply -f` reads it with a YAML decoder (`splitDocuments` and `decodeStrict` in `runtime/app/cli/resources.go`), so a JSON file is accepted; the loop itself was not run here. The file is the whole state, so the import also clears anything added to these skills by hand. These skill files have no `tools`; see Open.

The test `TestTheAssistantFilesImportFromTheCommandLine` (`runtime/app/cli`) imports the same files through the CLI code against a real Control API and PostgreSQL. It does not run this PowerShell.

## Open

- The tools are not linked to the skills. A skill file can name tools as `tools: [{server: NAME, tool: NAME}]`, which resolve only after the Robotelos MCP server is registered and its tools are synced in the account (`mcp-server sync-tools`); apply does not sync. The import does not use the tool names in `skill.json`, which are bare tool names without a server name.
- The agent itself, its model, and the `react` runtime with `fetch_skill` and approvals (MA-ASSIST-02).
- No MCP tool lists environments, deploys, rolls out or promotes (MA-ASSIST-03, proposed).
- Not checked: whether the listed tools return every version id that pinning an agent needs, and whether `set_model_credential` belongs in model-and-prompts.
