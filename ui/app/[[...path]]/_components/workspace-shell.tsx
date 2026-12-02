// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ReactNode } from "react";
import { RobotelosLogo } from "./robotelos-logo";

export type WorkspaceAccount = {
  id: string;
  name: string;
  slug?: string;
  is_personal_account: boolean;
  account_role?: string;
};

export type WorkspaceUser = {
  email: string;
  display_name?: string;
};

type NavigationItem = "projects" | "agents" | "conversations" | "members";

export function WorkspaceShell(props: {
  user: WorkspaceUser;
  accounts: WorkspaceAccount[];
  activeAccountID: string;
  activeItem: NavigationItem;
  onAccountChange?: (accountID: string) => void;
  children: ReactNode;
}) {
  const activeAccount = props.accounts.find((account) => account.id === props.activeAccountID);
  const projectSlug = activeAccount?.slug;
  const isProject = !!activeAccount && !activeAccount.is_personal_account && !!projectSlug;

  return (
    <div className="workspaceLayout">
      <aside className="workspaceSidebar">
        <a className="sidebarBrand" href="/" aria-label="Robotelos Projects"><RobotelosLogo /></a>
        <div className="workspaceSwitcher">
          <span className="sidebarLabel">WORKSPACE</span>
          <div className="workspaceSelectWrap">
            <span className="workspaceAvatar">{activeAccount?.name.slice(0, 1).toUpperCase() ?? "M"}</span>
            <select
              id="active-account"
              aria-label="Active account"
              value={props.activeAccountID}
              onChange={(event) => props.onAccountChange?.(event.target.value)}
              disabled={!props.onAccountChange}
            >
              {props.accounts.map((account) => (
                <option key={account.id} value={account.id}>
                  {account.is_personal_account ? `${account.name} (Personal)` : account.name}
                </option>
              ))}
            </select>
            <span className="workspaceChevron" aria-hidden="true">⌄</span>
          </div>
        </div>

        <nav className="workspaceNavigation" aria-label="Workspace navigation">
          <span className="sidebarLabel">APPLICATION</span>
          <a className={`workspaceNavItem ${props.activeItem === "projects" ? "selected" : ""}`} href="/" aria-current={props.activeItem === "projects" ? "page" : undefined}>
            <span className="navGlyph" aria-hidden="true">▦</span><span>Projects</span>
          </a>
          {isProject && <>
            <span className="sidebarLabel projectNavLabel">PROJECT</span>
            <a className={`workspaceNavItem ${props.activeItem === "agents" ? "selected" : ""}`} href={`/workspace/${encodeURIComponent(projectSlug)}/agents`} aria-current={props.activeItem === "agents" ? "page" : undefined}>
              <span className="navGlyph" aria-hidden="true">✳</span><span>Agents</span>
            </a>
            <a className={`workspaceNavItem ${props.activeItem === "conversations" ? "selected" : ""}`} href={`/workspace/${encodeURIComponent(projectSlug)}/conversations`} aria-current={props.activeItem === "conversations" ? "page" : undefined}>
              <span className="navGlyph" aria-hidden="true">◌</span><span>Conversations</span>
            </a>
            <a className={`workspaceNavItem ${props.activeItem === "members" ? "selected" : ""}`} href={`/workspace/${encodeURIComponent(projectSlug)}/members`} aria-current={props.activeItem === "members" ? "page" : undefined}>
              <span className="navGlyph" aria-hidden="true">♙</span><span>Members</span>
            </a>
          </>}
        </nav>

        <div className="sidebarProfile">
          <span className="profileAvatar">{props.user.email.slice(0, 1).toUpperCase()}</span>
          <span className="sidebarProfileName">{props.user.display_name || props.user.email}<small>{props.user.email}</small></span>
          <form action="/auth/logout" method="post"><button className="sidebarSignOut" type="submit" aria-label="Sign out" title="Sign out">↗</button></form>
        </div>
      </aside>
      <div className="workspaceMain">
        <div className="mobileWorkspaceBrand"><RobotelosLogo /></div>
        {props.children}
      </div>
    </div>
  );
}

export function WorkspacePageHeader(props: {
  breadcrumb: string[];
  title: string;
  description: string;
  action?: ReactNode;
}) {
  return (
    <header className="workspacePageHeader">
      <div>
        <nav className="pageBreadcrumbs" aria-label="Breadcrumb">
          {props.breadcrumb.map((part, index) => <span key={`${part}-${index}`}>{index > 0 && <b aria-hidden="true">/</b>}{part}</span>)}
        </nav>
        <h1>{props.title}</h1>
        <p>{props.description}</p>
      </div>
      {props.action && <div className="pageHeaderAction">{props.action}</div>}
    </header>
  );
}
