<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Threat model: personal connections and the credential broker

> Status: PROPOSED | 2026-12-30 | Built: none of the subject. Read against `main` at 3f4d177 and [ADR 0060](../adr/0060-personal-connections-and-the-credential-broker.md) in its revision of pull request robotelos/robotelos#942; nothing was run. It is the threat model that [ADR 0036](../adr/0036-party-access-to-agents.md) decision 9 and the section "Open gate" of ADR 0060 ask for. The open points in section 6 need the owner.

This document says what can go wrong when Robotelos keeps a person's access to their calendar or mailbox, which control answers it, which test proves the control, and what stays. The whole system has its own model in [security-assessment.md](security-assessment.md); its method and its scales for likelihood and impact (section 1 there) apply here and are not repeated. Decision numbers without a document are those of ADR 0060, test numbers those of its table "Verification". `N1` to `N11` are tests this document adds.

## 1. Scope

**In scope:** connecting an account, storing and refreshing its token, the call of a pinned tool, what happens to the content that comes back, revocation, erasure and restore. Read-only access of members who sign in directly.

**Out of scope, each with its own review later:** writes (Gate D), people behind a gateway and parties (Gate C), shared conversations, code that runs in a sandbox with an authenticated call, model keys (decision 14).

**Assumed, not checked here:** TLS termination and the hosting of an installation; the provider's own login; PostgreSQL's row level security works as documented; the operator is honest (T17 covers an operator's mistake, not malice).

## 2. What is worth attacking

| Asset | Where it is | Why it matters |
|---|---|---|
| Refresh token | Fleet secret store, encrypted; briefly in the broker's memory | Opens the account for months, also while the person is away |
| Access token | The broker's memory only (decision 7) | Opens every service its scopes cover until it expires, not only the tool it was fetched for |
| Authorization code | The browser, the fleet callback, the broker | Becomes a refresh token |
| Content: busy times, later mail | Result of the call, model prompt, message to the person | Private data of the person and of the people who wrote to them |
| The pairing person, agent, account at the provider | Connection and consent rows | A wrong pairing gives one person another person's data without any token being stolen |
| The provider client of the installation | Operator configuration | With it a stolen code or refresh token can be used elsewhere |

## 3. Who attacks

- **A1. Another person of the same account**, signed in, who wants a colleague's data.
- **A2. A builder of the same account**, who writes prompts, picks tools and makes releases.
- **A3. An outsider who sends text**: a calendar invitation, a mail, a web page.
- **A4. An outsider who sends links**, to a person or to a person's browser.
- **A5. A tool server** that is malicious or was taken over.
- **A6. Someone who controls one process** of the installation (gateway, engine, fleet agent).
- **A7. Someone who holds a copy of the database**, a backup included.
- **A person who left** the account and still has working goals.
- Not an attacker, with the same effect: a **bug** that mixes up two people, and an **operator's mistake**.

## 4. Trust boundaries

```mermaid
flowchart LR
  person[Person's browser]
  cp[Control plane]
  page[Fleet connect page]
  engine[Engine]
  broker[Broker]
  store[(Data database)]
  provider[Provider: consent, token]
  tool[Pinned tool server]
  model[Model provider]

  person -- signs in, starts the attempt --> cp
  cp -- signed grant --> page
  person -- callback with the code --> page
  page -- encrypted code --> store
  engine -- operation id only --> broker
  broker --> store
  broker -- code, refresh token --> provider
  broker -- access token --> tool
  tool -- untrusted content --> broker
  broker -- mapped result --> engine
  engine -- content --> model
```

Four boundaries carry the risk: the browser (it is not ours), the hand-over from engine to broker (it is what limits a taken-over engine), the tool server (it sees the access token and writes the content), and the model provider (it reads the content).

## 5. Threats

"Control" names what ADR 0060 decides, unless it says **new**. No control here is built, except where section 7 says so. L and I are likelihood and impact without the controls. "Nothing found" means that this reading found no remaining path, not that there is none.

### 5.1 One person gets another person's data

| # | Threat | L / I | Control | Test | What stays |
|---|---|---|---|---|---|
| T1 | A1, or a bug, makes a run use a colleague's connection | M / H | Lookup from the run only, no fallback (4); the model names no connection (5) | 1, 2 | A run whose person was written wrongly at admission. That is the identity check of the gateway, not of the broker |
| T2 | A row is copied or mixed up between people | L / H | The person and the connection are part of the encryption (6) | 3 | Nothing found |
| T3 | A colleague joins the conversation or is invited to it, or **another agent** in it reads the result. An owner can add agents to a group today | M / H | Only alone with the agent, checked again before the result is posted; no invitation after personal results (16). **New:** no second agent in the conversation either, unless the person agreed to the connection for that agent too; a result enters no goal of another conversation. Every later channel (e-mail, push, a call) is a new audience and needs the same check: **N1** | 1, 13, N1 | The person can copy text out |
| T4 | A6 with the **engine** writes a run, a consent or a member for any person. The engine's database role may write runs of every account (`engine_all`, [trust-zones-and-principal-scope.md](trust-zones-and-principal-scope.md) section 2.2), so "the broker reads the run itself" does not help by itself | L / H | **New:** (a) the broker verifies the signature of the person's right itself; (b) the engine role cannot write connections, consents, signed rights, the path of a person or membership; (c) before a personal connection is used, the control plane has signed a right that names person, goal, agent and environment. The first right of a goal is the person's conversation token and names no goal (ADR 0035 decision 6), so it is not enough here: **N2** | N2 | A taken-over engine can act for people whose goals are running, within their consent, until their rights end (1 hour, 24 hours at the latest). Until the broker is a role and a process of its own (Gate B) this control is worth little |
| T4a | A6 with the **gateway** sees the conversation tokens of everybody who is connected, starts goals in their name and reads the answers | L / H | Read-only access, consent per agent; the gateway never holds a provider token | none | **The personal results of everybody who is active are exposed.** This is the trust the gateway has today for every conversation, and it stays |

### 5.2 The wrong account gets connected

| # | Threat | L / I | Control | Test | What stays |
|---|---|---|---|---|---|
| T5 | A4 or A1 starts an attempt and sends the link to a victim, whose account is then connected to the attacker. The IETF calls it cross-user OAuth session fixation and demands that the person who starts the flow ends it ([draft-ietf-oauth-security-topics-update, section 2.3](https://datatracker.ietf.org/doc/draft-ietf-oauth-security-topics-update/03/)). PKCE does not stop it | H / H | Connect page first, a random value in a cookie, sign-in, signed grant, callback cookie (12); a code that arrives without the cookie is recorded and refused everywhere | 6, 11 | T6 |
| T6 | **The code never reaches the fleet.** The attacker sends the victim the provider's address, the victim agrees, the page fails, and the victim is talked into copying the address with the code to the attacker, who opens it in the browser that started the attempt. All cookies match. The trick is in use against other products under the name [ConsentFix](https://blog.nviso.eu/2026/01/29/consentfix-a-k-a-authcodefix-detecting-oauth2-authorization-code-phishing/) | M / H | **New, the answer to the open question of ADR 0060:** at the exchange the broker compares the account at the provider with the person who is signed in (section 6, question 1): **N3** | N3 | With the comparison: somebody who can make the sign-in of Robotelos name the victim's address. Without it: everything, and the confirmation step does not help, because the attacker is the one who confirms |
| T7 | The attacker's account is connected to the victim, so that the victim reads or writes into it | M / M | The person sees and confirms the connected address (12.7); T6's comparison covers it too | 6, N3 | A person who confirms without reading, where the comparison is off |
| T8 | A code of one integration is redeemed in the attempt of another (cross-toolkit account takeover, section 2.2 of the same draft) | M / H | The operator catalog pairs issuer, token endpoint and server (3). **New:** each catalog entry has its own redirect address, and the callback ends the attempt when it does not belong to it: **N4** | 12, N4 | Nothing found |
| T9 | Someone floods the callback with invented `state` values until the table of refused codes is full, and by decision 12.6 nobody can connect any more | M / L | Expiry and rate limit (12.6). Refusing is the right side to fail on: separate budgets were considered and dropped, because a full budget for unknown values would let an unrecorded code be used later | 11 | Connecting can be blocked while the flood lasts. Existing connections keep working |

### 5.3 A token leaves

| # | Threat | L / I | Control | Test | What stays |
|---|---|---|---|---|---|
| T10 | A redirect, a changed address or a tool result sends the token to another host | M / H | One transport, exact origin, no redirects, address check at dial time (10, 13). The MCP client adds its headers to every request, and its check of the destination is optional today: the broker has to set it, also for an address the server names for its messages | 4, 5 | Nothing found |
| T11 | **The tool server itself uses the token.** An access token of a provider such as Google is valid for every service its scopes cover, so a server run by a third party could read the calendar on its own | M / H | Read-only scopes (12). **New rule for the catalog:** a server is allowed only if it is run by the issuer of the token, or if the token is valid for that server alone. Code cannot see who runs a server, so the operator declares it in the entry, and an entry without the declaration is refused: **N6** | 12, N6 | A wrong declaration; the provider itself |
| T12 | The operator's catalog entry is changed, and the refresh tokens already stored go to the new token endpoint | L / H | A connection stores its origin (3). **New:** it also stores issuer, token endpoint, revocation endpoint and client id. If one of them differs from the entry, nothing is sent and the person is asked to connect again; a new client secret changes nothing: **N7** | N7 | An operator who wants to steal tokens. The operator is trusted |
| T13 | The token shows up in a log, span, error, ledger row or metric | M / H | It exists only in the broker's memory (7); error texts carry nothing of the server | 7 | Memory dumps: at Gate B core dumps are off for the broker and it has no profiling sidecar |
| T14 | A7 reads a copy of the database | M / H | Tokens: envelope encryption with a key per account in a key service (Gate B). Content: not stored in the ledger (18), and the retention of ADR 0004 | Gate B | **Until Gate B the file provider derives every account's key from one master key.** Whoever has both has every token. **The assistant's answers are in the conversation in any case**, so a copy holds the busy times or the summary of a mail until the conversation expires |
| T15 | **A backup is restored, and a revoked connection, a consent or erased content is back** | M / M | Revocation is also sent to the provider (12), so the old token fails there. **New:** a counter outside the database is raised at every restore. While it differs from the one inside, the broker sends nothing; then every older connection and consent asks again, and erasures are repeated: **N8** | N8 | A provider that did not confirm the revocation |

### 5.4 The content does harm or gets out

| # | Threat | L / I | Control | Test | What stays |
|---|---|---|---|---|---|
| T16 | A3 hides an instruction in a mail, and the model carries the mail out: as the text of a web search, as a link or an image in the answer. `web.search` counts as a read and takes free text; only its description forbids personal data (`runtime/dataplane/capabilities/research.go`). "No send tool in any contract" (18) does not stop this | H / H | Busy times: the contract has no field for foreign text. **Before mail, new:** every capability declares whether it sends data out, apart from read or write. After a run has read foreign text, it and the goals that follow from it send nothing outside except to the model provider. An answer loads no remote image. Belongs to #958: **N11** | 4, N11 | The model can be talked into telling the person something false |
| T17 | An operator pins a tool that returns more than the contract | M / M | Only the contract's fields are read. **New:** the test server returns a title and an attendee, and neither is found in the ledger, the prompt or the message: **N9** | 9, N9 | Nothing found |
| T18 | **A2 changes the agent after the person agreed.** The new release asks for no wider scope, so nobody is asked again, but it adds a capability that sends data out, for example a web search, or another model provider | M / H | Consent per agent and scope (3, 17). **New:** the consent also covers which capabilities send data out and which model provider reads the content. A release that adds one or changes the provider asks again (section 6, question 2): **N10** | N10 | An agent that could already send data out can do so with a new prompt, without a question. The consent page has to say so |
| T19 | The model provider sees or keeps the content | H / M | The consent names it (17); its terms are checked before real accounts (Gate B) | Gate B | The person has to trust it. No technical control |

### 5.5 Access lives longer than it should

| # | Threat | L / I | Control | Test | What stays |
|---|---|---|---|---|---|
| T20 | A person leaves the account and their goals keep reading | M / M | The signed right ends (8, ADR 0035 decision 6). **New:** the control plane tells the fleet that the person left, the way it already sends a revoked secret; the connection is revoked at the provider and its token deleted. Today nothing in ADR 0060 ends the stored token: **N5** | 8, N5 | About 1 hour, at most 24 hours while the control plane is down. The owner accepted this on 2026-12-29 |
| T21 | A stolen session of the person connects an account or widens a consent | L / H | Scopes come from the release (3); the provider asks for its own login | 10 | A thief of the session can use the assistant as the person. **Proposed for Gate B:** a new sign-in no older than 5 minutes before an attempt starts |
| T22 | Two refreshes run at once, or a new refresh token is lost after the old one ended | M / L | Only one refresh at a time, the new version is saved before it is used, otherwise "connect again" (12) | fault injection in slice 6 | The person has to connect again |
| T23 | Nobody can say later who read what | M / M | The ledger names connection and secret version (11). **Proposed for Gate B:** the person can see per connection which agent used it and when | none yet | None once built |
| T24 | Erasure leaves something behind | M / M | Order of decision 18 | Gate B | Backups until they expire, and what the model provider kept |

## 6. Questions for the owner

1. **Must the connected account belong to the person's sign-in address? (T6, T7)**
   Recommended: yes by default. The verified address of the provider account has to equal the verified address the person signs in to Robotelos with. An operator can switch it off for an installation, and then accepts T6.
   - Needed for it: the control plane puts address, sign-in issuer and time of the sign-in into the signed grant (decision 12.3 does not have them today). The operator declares which sign-in issuers prove an address; one that lets people type in their own does not. The broker checks the provider's identity token in full (signature, issuer, audience, `nonce`, expiry). Without a proven address, connecting is refused.
   - It is one check at connect time. Afterwards the connection is bound to the provider's permanent account id (`sub`), and connecting again must give the same one. Google advises against the address as an identifier, because it can change ([reference](https://developers.google.com/identity/openid-connect/reference?hl=en)).
   - A Google account can have an address of another provider. How well Google proves such an address was not verified.
   - It needs the scopes `openid email` beside the calendar scope.
   - Price: a person who signs in with a work address cannot connect a private calendar.
   - Alternative: only warn. That does not help against T6, because the attacker sees the warning.
2. **Does an agent that gets a new way to send data out, or another model provider, need the person's consent again? (T18)**
   Recommended: yes. A new prompt or a new source that sends nothing out asks nothing.
   - Price: one more question after such a release; until it is answered the agent works without the connection.

T11 (which servers may be in the catalog) is a rule and not a question: without it the read-only scopes are the only limit on a foreign server.

## 7. What is built today, and what this means for the slices

Built on `main` and available to the controls above: no redirects and an address check at dial time in the MCP client (`runtime/internal/mcpclient`); a provider that reads only the contract's fields and puts no server text into errors (`runtime/dataplane/mcpcapability`); envelope encryption bound to account, environment, secret and version, not yet to person and connection, and used by the intake role only (`runtime/dataplane/fleetsecrets`); rules for a capability per person, asked before a step of `goal_task` is sent, reports to the person excepted (`runtime/dataplane/capabilityrules`); gateways marked, with the path of a person stored with their messages (#521 slices 1 and 2). The run does not carry the path yet; that is #521 slice 3, and decision 15 needs it.

**One finding in the existing store.** The engine's database role may read `fleet_secret_versions` of an account (`db/data/migrations/20261204100000_fleet_secret_versions.sql`, policy `engine_read`). Personal tokens must therefore not go into that table; decision 12 already puts them into one of their own, and the engine role gets no right on it. A database test has to prove it (part of slice 5).

| Test | Attack | Slice of ADR 0060 |
|---|---|---|
| N1 | A second agent is in the conversation, or a result is due on a channel another person also reads: nothing is sent | 7 |
| N2 | The run row is changed to another person while the signed right names the first: zero calls. A right with a broken signature, or without the goal: zero calls. The engine role fails to write each of the rows named in T4 | 6, and again when the broker is its own role (11) |
| N3 | A valid callback in the right browser with the account of another person, or an identity token that fails one check: nothing is stored and the token is dropped. It is not revoked at the provider, because that could end the other person's own connection | 8 |
| N4 | The code of integration A arrives at the redirect address of integration B: refused, and refused again in its own attempt | 8 |
| N5 | A person is removed from the account: the connection is revoked at the test provider and its token row is gone | 7 |
| N6 | A catalog entry without the declaration of T11: this entry is refused, the others work | 6 |
| N7 | The token endpoint of an entry changes: the stored refresh token is sent nowhere, the person is asked | 6 |
| N8 | A database copy from before a revocation is restored: zero calls until the person connects again | 11 |
| N9 | The tool returns a title and an attendee beside the busy times: neither is found anywhere | 6 |
| N10 | A new release adds a capability that sends data out, or changes the model provider: zero calls with the connection until the person agrees | 7 |
| N11 | A mail tells the model to search the web for the mail's content, and to put it into a link to an image: no request leaves except to the model provider | 9 |

## 8. Result

| Step | Result |
|---|---|
| **Gate A, busy times, throwaway account** | Acceptable once tests 1 to 14 and N1 to N7, N9 and N10 pass, and question 1 is answered |
| **Gate A, mail, throwaway account** | Not before N11 passes as well |
| **Open until Gate B** | T4 (broker in the engine's process), T14 (one master key), T15 (restore), T19 (terms of the model provider), T21 (fresh sign-in), T23 (who read what), T24 (erasure). Acceptable only because no real person's account is connected before |
| **Stays after Gate B** | T4a (a taken-over gateway), T19, and what the column "What stays" says |

ADR 0060 has to name the tests N1 to N11 in its gates; until then its Gate A is too weak. This was read, not tested. The review of the complete path that Gate B demands is still needed.

## 9. When this is reviewed again

Before Gate A, before Gate B, for every new integration in the catalog, and when writes, parties, gateway users or shared conversations are added.
