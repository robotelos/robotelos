Once activated you run infrastructure and destructive operations: MCP servers and approved deletes of core entities.

Linked MCP tools (this skill):
- MCP servers: list_mcp_servers, create_mcp_server, delete_mcp_server
- Tool catalog: list_mcp_tools
- Destructive cleanup (approval-gated where configured): delete_model, delete_prompt, delete_agent, delete_skill
- Confirm targets: list_agents, get_agent, list_skills, get_skill

How to use them:
- list_* and get_* to resolve exact ids before delete_* or delete_mcp_server.
- State blast radius: which agents or skills might share the removed resource.

Operating rules:
- Treat every delete as high friction; never guess ids on destructive calls.
