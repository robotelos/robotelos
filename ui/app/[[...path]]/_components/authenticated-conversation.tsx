// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useEffect, useRef, useState, type FormEvent } from "react";
import { ControlApiError } from "@robotelos/control-api";
import { ConversationTargetUnavailableError, issueConversationToken } from "../../../lib/conversation-token";
import { commandID, type Event, RoboCoPClient } from "../_lib/robocop-client";
import { WorkspacePageHeader, WorkspaceShell, type WorkspaceAccount, type WorkspaceUser } from "./workspace-shell";

type Account = { id: string; slug?: string; name: string; is_personal_account: boolean };
type CurrentUser = { userId: string; email: string; displayName: string; activeAccountId: string };
type ControlAccount = { id: string; slug: string; name: string; isPersonalAccount: boolean; accountRole: string };
type Snapshot = { timeline: { events: Event[] } };
type SubscribeResult = { snapshot?: Snapshot };
type TokenResponse = { accessToken: string; participantId: string };

export function AuthenticatedConversation() {
  const client = useRef<RoboCoPClient | null>(null);
  const account = useRef<Account | null>(null);
  const [events, setEvents] = useState<Event[]>([]);
  const [message, setMessage] = useState("");
  const [status, setStatus] = useState("Checking your session…");
  const [state, setState] = useState<"loading" | "signed-out" | "ready" | "error">("loading");
  const [busy, setBusy] = useState(false);
  const [conversationID, setConversationID] = useState("");
  const [participantID, setParticipantID] = useState("");
  const [displayName, setDisplayName] = useState("You");
  const [workspaceUser, setWorkspaceUser] = useState<WorkspaceUser | null>(null);
  const [accounts, setAccounts] = useState<WorkspaceAccount[]>([]);
  const slug = decodeURIComponent(window.location.pathname.split("/")[2] ?? "");

  useEffect(() => {
    let active = true;
    let connectedClient: RoboCoPClient | null = null;
    void (async () => {
      const [userResponse, accountsResponse] = await Promise.all([
        fetch("/api/v1/users/me", { credentials: "same-origin" }),
        fetch("/api/v1/accounts", { credentials: "same-origin" }),
      ]);
      if (userResponse.status === 401) {
        if (active) setState("signed-out");
        return;
      }
      if (!userResponse.ok || !accountsResponse.ok) throw new Error("Your Robotelos workspace could not be loaded.");
      const currentUser = await userResponse.json() as CurrentUser;
      const accountList = await accountsResponse.json() as { accounts: ControlAccount[] };
      const availableAccounts: Account[] = accountList.accounts.map((item) => ({
        id: item.id,
        slug: item.slug,
        name: item.name,
        is_personal_account: item.isPersonalAccount,
      }));
      const selected = availableAccounts.find((item) => item.slug === slug || (!item.slug && item.id === slug));
      if (!selected) throw new Error("You do not have access to this Project.");
      account.current = selected;
      setDisplayName(currentUser.displayName || currentUser.email);
      setWorkspaceUser({ email: currentUser.email, display_name: currentUser.displayName });
      setAccounts(accountList.accounts.map((item) => ({
        id: item.id,
        slug: item.slug,
        name: item.name,
        is_personal_account: item.isPersonalAccount,
        account_role: item.accountRole,
      })));

      if (currentUser.activeAccountId !== selected.id) {
        const selection = await fetch("/api/v1/users/me/active-account", {
          method: "POST",
          credentials: "same-origin",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ accountId: selected.id }),
        });
        if (!selection.ok) throw new Error("The Project could not be selected.");
      }

      // Through the generated client, for the environment and the fleet of the gateway behind /robocop.
      const requestToken = async (): Promise<TokenResponse> => {
        try {
          return await issueConversationToken(selected.id);
        } catch (error) {
          if (error instanceof ControlApiError && error.status === 400 && error.message === "conversation access is not configured") {
            throw new Error("Conversation access is not configured on the Go API.");
          }
          if (error instanceof ConversationTargetUnavailableError) throw error;
          throw new Error("Conversation access could not be authorized.");
        }
      };
      const getToken = async () => (await requestToken()).accessToken;

      const token = await requestToken();
      if (!active) return;
      setParticipantID(token.participantId);

      const c = new RoboCoPClient(getToken, (incoming) => {
        if (!active) return;
        setEvents((current) => {
          const known = new Set(current.map((event) => event.event_id));
          return [...current, ...incoming.filter((event) => !known.has(event.event_id))];
        });
      });
      connectedClient = c;
      client.current = c;
      const stream = c.connect();
      void stream.catch((error: unknown) => {
        if (active) setStatus(error instanceof Error ? error.message : "Conversation stream disconnected.");
      });
      await c.ready();
      await c.request("initialize", {
        protocol_versions: ["1"],
        conversation_versions: [1],
        client: { name: "robotelos-web", version: "0.1.0", kind: "text" },
      });

      const existingID = new URLSearchParams(window.location.search).get("conversation");
      if (existingID) {
        const result = await c.request<SubscribeResult>("subscribe", { conversation_id: existingID });
        if (!result.snapshot) throw new Error("The conversation could not be recovered.");
        setConversationID(existingID);
        setEvents(result.snapshot.timeline.events);
        setStatus("Connected · durable conversation");
      } else {
        setStatus("Connected to the Project conversation service");
      }
      if (active) setState("ready");
    })().catch((error: unknown) => {
      if (!active) return;
      setStatus(error instanceof Error ? error.message : "Could not connect to Robotelos.");
      setState("error");
    });
    return () => {
      active = false;
      connectedClient?.close();
      if (client.current === connectedClient) client.current = null;
    };
  }, [slug]);

  async function startConversation() {
    const c = client.current;
    if (!c || busy) return;
    setBusy(true);
    setStatus("Creating a conversation…");
    try {
      const receipt = await c.request<{ conversation_id: string }>("command", {
        command_id: commandID(),
        type: "robotelos.create_conversation",
        content: { kind: "direct", title: "Conversation", participants: [{ agent_id: "mock" }] },
      });
      if (!receipt.conversation_id) throw new Error("The conversation was not created.");
      const id = receipt.conversation_id;
      const result = await c.request<SubscribeResult>("subscribe", { conversation_id: id });
      setConversationID(id);
      setEvents(result.snapshot?.timeline.events ?? []);
      window.history.replaceState({}, "", `${window.location.pathname}?conversation=${encodeURIComponent(id)}`);
      setStatus("Connected · durable conversation");
    } catch (error) {
      setStatus(error instanceof Error ? error.message : "Could not create a conversation.");
    } finally {
      setBusy(false);
    }
  }

  async function send(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const text = message.trim();
    const c = client.current;
    if (!text || !conversationID || !c || busy) return;
    setBusy(true);
    setMessage("");
    try {
      await c.request("command", {
        command_id: commandID(),
        type: "robotelos.submit_message",
        conversation_id: conversationID,
        content: { parts: [{ text }] },
      });
    } catch (error) {
      setStatus(error instanceof Error ? error.message : "Message failed.");
      setMessage(text);
    } finally {
      setBusy(false);
    }
  }

  async function changeAccount(accountID: string) {
    const response = await fetch("/api/v1/users/me/active-account", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ accountId: accountID }),
    });
    if (!response.ok) return;
    const selected = accounts.find((item) => item.id === accountID);
    window.location.assign(selected?.is_personal_account ? "/" : `/workspace/${encodeURIComponent(selected?.slug ?? accountID)}/conversations`);
  }

  const messages = events.filter((event) => event.type === "robotelos.message");
  const loginHref = `/auth/login?next=${encodeURIComponent(window.location.pathname + window.location.search)}`;

  if (!account.current || !workspaceUser || state === "signed-out") {
    return <main className="authPage"><section className="authCard"><div className="authBrand"><a href="/" aria-label="Back to Projects"><span className="brandMark">M</span></a></div>{state === "signed-out" ? <><h1>Sign in to continue</h1><p>Your Project conversation is available after you sign in.</p><a className="authButton" href={loginHref}>Sign in <span>→</span></a></> : <><h1>{state === "error" ? "Could not open conversations" : "Loading conversations…"}</h1><p role={state === "error" ? "alert" : undefined}>{status}</p>{state === "error" && <button className="authButton" onClick={() => window.location.reload()}>Try again <span>↻</span></button>}</>}</section></main>;
  }

  return (
    <WorkspaceShell user={workspaceUser} accounts={accounts} activeAccountID={account.current.id} activeItem="conversations" onAccountChange={(id) => void changeAccount(id)}>
      <main className="workspacePage conversationRoutePage">
        <WorkspacePageHeader breadcrumb={["Projects", account.current.name, "Conversations"]} title="Conversations" description="Continue work with the agents in this Project." />
        <section className="conversationArea">
          <div className="conversationHead"><div><h2>Let’s work through it.</h2><p>Your conversation is saved to the Project and can be reopened from this link.</p></div><div className="agentBadge"><span className="agentOrb">✳</span><span><b>Assistant</b><small>Development agent · v1</small></span><i/></div></div>
          {state === "loading" && <div className="thread"><p>{status}</p></div>}
          {state === "error" && <section className="emptyState"><h3>Could not open conversations</h3><p role="alert">{status}</p><button className="composerButton" onClick={() => window.location.reload()}>Try again</button></section>}
          {state === "ready" && <>
            <div className="thread">
              {messages.length === 0 ? <div className="emptyState"><div className="emptyOrb">✳</div><h3>{conversationID ? "Start a conversation" : "No conversation open"}</h3><p>{conversationID ? "Send a message to the Project assistant. Messages and replies are stored in the durable conversation." : "Create a new conversation in this Project."}</p>{!conversationID && <button className="composerButton" disabled={busy} onClick={() => void startConversation()}>{busy ? "Creating…" : "New conversation"}</button>}</div> : messages.map((item) => {
                const text = item.content.parts?.map((part) => part.text ?? "").join("") ?? "";
                const mine = item.sender === participantID;
                return <article className={`message ${mine ? "mine" : "theirs"}`} key={item.event_id}><div className="messageAvatar">{mine ? displayName.slice(0, 1).toUpperCase() : "✳"}</div><div className="messageBody"><div className="messageMeta">{mine ? "You" : "Assistant"}<span>{new Date(item.created_at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}</span></div><div className="bubble">{text}</div></div></article>;
              })}
            </div>
            {conversationID && <form className="composer" onSubmit={(event) => void send(event)}><textarea aria-label="Message" value={message} onChange={(event) => setMessage(event.target.value)} placeholder="Message the assistant…" rows={2} onKeyDown={(event) => { if (event.key === "Enter" && !event.shiftKey) { event.preventDefault(); event.currentTarget.form?.requestSubmit(); } }}/><div className="composerFooter"><span><kbd>Enter</kbd> to send <span className="muted">·</span> <kbd>Shift + Enter</kbd> for a new line</span><button type="submit" disabled={busy || !message.trim()}>{busy ? "Sending…" : "Send message"}<span>↑</span></button></div></form>}
          </>}
          <div className="statusLine"><span className="statusDot"/> {status}{conversationID && <><span className="muted"> · </span><a className="conversationLink" href={`${window.location.pathname}?conversation=${encodeURIComponent(conversationID)}`}>Open this conversation</a></>}</div>
        </section>
      </main>
    </WorkspaceShell>
  );
}
