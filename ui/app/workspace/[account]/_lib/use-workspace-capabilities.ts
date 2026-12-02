// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

/**
 * What the signed-in member may do in the workspace, as the pages ask for it.
 *
 * The Control API is the one place
 * that decides: the database refuses a write the role does not allow (row-level security and the
 * `prompts.manage` / `models.manage` permissions), and the page shows the refusal. So the pages show
 * every control, and the refusal is the answer. Hiding a button per role needs the account's permissions
 * from the API (open item: Account.permissions).
 */
export interface WorkspaceCapabilities {
  canCreatePrompts: boolean;
  canUpdatePrompts: boolean;
  canDeletePrompts: boolean;
  canCreateSkills: boolean;
  canUpdateSkills: boolean;
  canDeleteSkills: boolean;
  canCreateAgents: boolean;
  canUpdateAgents: boolean;
  canDeleteAgents: boolean;
  canCopyAssetsAcrossProjects: boolean;
}

const CAPABILITIES: WorkspaceCapabilities = {
  canCreatePrompts: true,
  canUpdatePrompts: true,
  canDeletePrompts: true,
  canCreateSkills: true,
  canUpdateSkills: true,
  canDeleteSkills: true,
  canCreateAgents: true,
  canUpdateAgents: true,
  canDeleteAgents: true,
  // Copying an asset into another project is not part of the platform yet.
  canCopyAssetsAcrossProjects: false,
};

export function useWorkspaceCapabilities(): WorkspaceCapabilities {
  return CAPABILITIES;
}
