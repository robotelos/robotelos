// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package permissions defines the management permission names carried by the Control API.
package permissions

// Permission names what an operation needs from the caller. A role holds a permission when the
// role_permissions table says so, so what a role may do is data an account owner can change, not
// a level in the code. The names follow the predecessor where the meaning is the same.
type Permission string

const (
	PermAgentsRead         Permission = "agents.read"         // read agents, drafts, versions and releases
	PermAgentsCreate       Permission = "agents.create"       // create an agent
	PermAgentsUpdate       Permission = "agents.update"       // edit a draft
	PermVersionsPublish    Permission = "versions.publish"    // freeze a draft into a version
	PermAgentsDeploy       Permission = "agents.deploy"       // apply a rollout (a version) to an environment
	PermDeploymentsRead    Permission = "deployments.read"    // read environments, rollouts and their history
	PermDeploymentsManage  Permission = "deployments.manage"  // stop an environment serving; change production directly
	PermEnvironmentsManage Permission = "environments.manage" // turn the optional environments on or off
	PermEvaluationsRecord  Permission = "evaluations.record"  // record evidence a promotion relies on
	PermPromotionsRead     Permission = "promotions.read"     // read promotions
	PermPromotionsRequest  Permission = "promotions.request"  // ask for, and withdraw, a promotion
	PermPromotionsReview   Permission = "promotions.review"   // approve or reject a promotion
	PermAuditRead          Permission = "audit.read"          // read the audit trail of the account
	PermModelsRead         Permission = "models.read"         // read the account's AI models
	PermModelsManage       Permission = "models.manage"       // create, change, archive and delete AI models and set their credentials
	PermPromptsRead        Permission = "prompts.read"        // read the account's prompts and the personal prompts of the caller
	PermPromptsManage      Permission = "prompts.manage"      // create, change, duplicate and delete prompts
	PermSkillsRead         Permission = "skills.read"         // read the account's skills and the personal skills of the caller
	PermSkillsManage       Permission = "skills.manage"       // create, change, duplicate and delete skills
	PermMcpRead            Permission = "mcp.read"            // read the account's MCP servers and their tools
	PermMcpManage          Permission = "mcp.manage"          // create, change, archive and delete MCP servers, sync their tools, run a tool, set their credentials
	PermPersonasRead       Permission = "personas.read"       // read account personas and the caller's personal personas
	PermPersonasManage     Permission = "personas.manage"     // create, change, duplicate and delete personas
	PermTestsRead          Permission = "tests.read"          // read account test fixtures and the caller's personal fixtures
	PermTestsManage        Permission = "tests.manage"        // create, change, duplicate and delete test fixtures
	PermChannelsRead       Permission = "channels.read"       // read the account's workspace channels
	PermChannelsManage     Permission = "channels.manage"     // create, change and delete workspace channels
	PermUsageRead          Permission = "usage.read"          // read what the account has used of its allowance
	PermUsageManage        Permission = "usage.manage"        // set and clear a member's budget
	PermBillingRead        Permission = "billing.read"        // read the account's plan and the plans it can move to
	PermBillingManage      Permission = "billing.manage"      // subscribe the account to a plan, change the plan, cancel it
)

// Permissions lists every permission the control plane asks for, in a stable order.
func Permissions() []Permission {
	return []Permission{
		PermAgentsRead, PermAgentsCreate, PermAgentsUpdate, PermVersionsPublish, PermAgentsDeploy,
		PermDeploymentsRead, PermDeploymentsManage, PermEnvironmentsManage, PermEvaluationsRecord,
		PermPromotionsRead, PermPromotionsRequest, PermPromotionsReview, PermAuditRead,
		PermModelsRead, PermModelsManage, PermPromptsRead, PermPromptsManage, PermSkillsRead, PermSkillsManage, PermMcpRead, PermMcpManage,
		PermPersonasRead, PermPersonasManage, PermTestsRead, PermTestsManage, PermChannelsRead, PermChannelsManage, PermUsageRead, PermUsageManage,
		PermBillingRead, PermBillingManage,
	}
}
