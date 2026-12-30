// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useEffect, useState, type FormEvent } from "react";
import { robotelosVersion } from "~/lib/version";
import { RobotelosLogo } from "./robotelos-logo";
import { WorkspacePageHeader, WorkspaceShell } from "./workspace-shell";

type Session = {
  user: { user_id: string; email: string; display_name?: string };
  accounts: Account[];
  active_account_id: string;
};

type Account = {
  id: string;
  name: string;
  slug?: string;
  is_personal_account: boolean;
  account_role: string;
};

type State = "loading" | "signed-out" | "signed-in" | "error";

type ControlAccount = {
  id: string;
  name: string;
  slug: string;
  isPersonalAccount: boolean;
  accountRole: string;
};

type CurrentUser = {
  userId: string;
  email: string;
  displayName: string;
  activeAccountId: string;
};

function fromControlAccount(account: ControlAccount): Account {
  return {
    id: account.id,
    name: account.name,
    slug: account.slug,
    is_personal_account: account.isPersonalAccount,
    account_role: account.accountRole,
  };
}

export function AuthLanding() {
  const [state, setState] = useState<State>("loading");
  const [session, setSession] = useState<Session | null>(null);
  const [accountDirectory, setAccountDirectory] = useState<Account[]>([]);
  const [projectName, setProjectName] = useState("");
  const [creating, setCreating] = useState(false);
  const [projectError, setProjectError] = useState("");
  const [accountError, setAccountError] = useState("");

  useEffect(() => {
    let active = true;
    void Promise.all([
      fetch("/api/v1/users/me", { credentials: "same-origin" }),
      fetch("/api/v1/accounts", { credentials: "same-origin" }),
    ]).then(async ([response, accountsResponse]) => {
      if (!active) return;
      if (response.status === 401) {
        setState("signed-out");
        return;
      }
      if (!response.ok || !accountsResponse.ok) throw new Error("Workspace data could not be loaded");
      const currentUser = await response.json() as CurrentUser;
      const accountList = await accountsResponse.json() as { accounts: ControlAccount[] };
      const accounts = accountList.accounts.map(fromControlAccount);
      setSession({
        user: { user_id: currentUser.userId, email: currentUser.email, display_name: currentUser.displayName },
        accounts,
        active_account_id: currentUser.activeAccountId,
      });
      setAccountDirectory(accounts);
      setState("signed-in");
    }).catch(() => {
      if (active) setState("error");
    });
    return () => { active = false; };
  }, []);

  async function createProject(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const name = projectName.trim();
    if (!name || !session) return;
    setCreating(true);
    setProjectError("");
    try {
      const response = await fetch("/api/v1/accounts", {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name }),
      });
      if (!response.ok) {
		setProjectError(response.status === 400 ? "Project names can contain up to 255 characters." : "Project could not be created. Try again.");
        return;
      }
      const account = fromControlAccount(await response.json() as ControlAccount);
      setSession((current) => current ? { ...current, accounts: [...current.accounts, account] } : current);
      setAccountDirectory((current) => [...current, account]);
      setProjectName("");
    } catch {
      setProjectError("Robotelos could not be reached. Try again.");
    } finally {
      setCreating(false);
    }
  }

  async function selectAccount(accountID: string) {
    setAccountError("");
    try {
      const response = await fetch("/api/v1/users/me/active-account", {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ accountId: accountID }),
      });
      if (!response.ok) {
        setAccountError(response.status === 404 ? "You are no longer a member of that account." : "Account could not be selected.");
        return;
      }
      setSession((current) => current ? { ...current, active_account_id: accountID } : current);
    } catch {
      setAccountError("Robotelos could not be reached. Try again.");
    }
  }

  if (state === "signed-in" && session) {
    const projects = accountDirectory.filter((account) => !account.is_personal_account);
    return (
      <WorkspaceShell
        user={session.user}
        accounts={session.accounts}
        activeAccountID={session.active_account_id}
        activeItem="projects"
        onAccountChange={(accountID) => void selectAccount(accountID)}
      >
        <main className="workspacePage">
          <WorkspacePageHeader breadcrumb={["Home", "Projects"]} title="Projects" description="All Projects you’re a member of." />
          {accountError && <p className="accountError" role="alert">{accountError}</p>}
          <section className="entityCard projectsCard">
            <header className="entityCardHeader"><div><h2>Your Projects</h2><p>Projects you can access in this workspace.</p></div><span className="countBadge">{projects.length}</span></header>
            <div className="membersTableWrap"><table className="membersTable projectsTable"><thead><tr><th>Project</th><th>Role</th><th className="projectActionsHeading">Actions</th></tr></thead><tbody>
              {projects.map((account) => <tr className="projectEntry" key={account.id}>
                <td><span className="projectCell"><span className="projectGlyph">{account.name.slice(0, 1).toUpperCase()}</span><span><b>{account.name}</b><small>{account.slug || "Project"}</small></span></span></td>
                <td><span className="roleBadge">{account.account_role}</span></td>
                <td><div className="projectRowActions"><a href={`/workspace/${encodeURIComponent(account.slug ?? account.id)}/agents`}>Open Agents</a><a href={`/workspace/${encodeURIComponent(account.slug ?? account.id)}/conversations`}>Open conversations</a><a href={`/workspace/${encodeURIComponent(account.slug ?? account.id)}/members`}>Manage members</a></div></td>
              </tr>)}
              {projects.length === 0 && <tr><td colSpan={3} className="emptyTableCell">You don’t have any Projects yet.</td></tr>}
            </tbody></table></div>
          </section>
          <section className="entityCard createProjectCard">
            <header className="entityCardHeader"><div><h2>Create a Project</h2><p>Start a workspace for your team.</p></div></header>
            <form className="projectForm" onSubmit={createProject}>
              <label htmlFor="project-name">Project name</label>
              <div><input id="project-name" value={projectName} onChange={(event) => setProjectName(event.target.value)} maxLength={255} placeholder="Enter a Project name" required /><button type="submit" disabled={creating || !projectName.trim()}>{creating ? "Creating…" : "Create"}</button></div>
              {projectError && <p role="alert">{projectError}</p>}
            </form>
          </section>
        </main>
      </WorkspaceShell>
    );
  }

  return (
    <main className="authPage">
      <section className="authCard" aria-live="polite">
        <div className="authBrand"><RobotelosLogo /></div>
        {state === "loading" && <p>Checking your session…</p>}
        {state === "signed-out" && <>
          <p className="eyebrow">YOUR AGENT WORKSPACE</p>
          <h1>Sign in to Robotelos</h1>
          <p>Use your organization’s identity provider. Robotelos creates your personal account the first time you sign in.</p>
          <a className="authButton" href="/auth/login">Continue with your identity provider <span>→</span></a>
        </>}
        {state === "error" && <>
          <p className="eyebrow">CONNECTION ISSUE</p>
          <h1>Could not load your session</h1>
          <p>Check that the Robotelos Web API is running and try again.</p>
          <button className="authButton" onClick={() => window.location.reload()}>Try again <span>↻</span></button>
        </>}
      </section>
      <footer>
        Identity is managed by your configured OIDC provider. Robotelos stores your account and Project access.{" "}
        <span data-test="robotelos-version">Version {robotelosVersion}</span>
      </footer>
    </main>
  );
}
