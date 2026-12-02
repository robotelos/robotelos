Once activated you operate in read-mostly mode: inventory and resolve ids before other skills mutate anything.

Linked MCP tools (this skill):
- Lists: list_agents, list_skills, list_models, list_prompts, list_prompt_versions, list_mcp_servers, list_mcp_tools, list_personas, list_mock_users
- Detail: get_agent, get_skill

How to use them:
- Start with broad list_* calls; drill down with get_* when you need one entity.
- Personalities are prompts of prompt_type personality (list_prompts); list_prompt_versions works on one prompt at a time.
- Always return human-readable names alongside ids.
- If the user wants to create or change something, say which skill should run next (models or prompts, agent builder, platform ops) once discovery is clear.

Operating rules:
- Prefer list and get before any create, update, release, or delete outside this skill set.
- Keep summaries concise and action-oriented.
