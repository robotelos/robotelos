<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Agent Playground: plan (text and voice)

> Status: PLAN | 2026-11-25 | Executed in part: P1 (text) is built by its last section, and `ui/lib/robocop` exists on this branch. P2 to P6 were not checked. The owner's agreement to the whole plan is not recorded in the document.

**Status when written:** plan for agreement (2026-11-19). Nothing is built. This plan is for the playground in the web UI
(`web-ui-status.md`, [ADR 0012](../adr/0012-react-web-and-go-backend.md)); it adds the playground to its order of work and ties it to the voice and
conversation work in `voice-livekit-integration.md` and `voice-quality-test-plan.md`.

**Goal.** A person can open the playground in the new web UI, pick an agent and a version, talk to it by text
or by voice, answer its questions by tap or by speech, see what happened, and do so against a local stack with
one command. This is the manual counterpart of the automated end to end suite: same protocol, same gateway, same
widgets.

## 1. What the playground is in the earlier web UI

Route `workspace/[account]/chat` and `chat/voice` (about 12,600 lines in `apps/web/app/workspace/[account]/chat`):

| Part | What it does | Size |
|---|---|---|
| Single agent chat | conversation with one agent version, streamed, with tool and reasoning display | 1,350 lines |
| Comparison mode | two agent versions side by side with one input | 1,220 |
| Config bar | agent, version, channel, mock user to simulate | 400 |
| Thread sidebar, thread index | list and reopen earlier test conversations | 630 |
| Internals drawer, state machine trace, customer-safe timeline | what the agent did | 2,000 |
| Test datasets | save a conversation as a dataset, load one | 520 |
| Voice, single agent | LiveKit room panel for one agent (`livekit-voice-panel`) | 860 |
| Voice, rooms | several simulated participants in one room, wake phrases | 1,470 |
| Voice, IMS SIP phone | lab phone (operator specific) | 1,030 |

It depends on things that do not exist in the new stack: a Supabase session token, `@robotelos/agent-chat` hooks
(an AI-SDK chat against the agent runtime), simulation tokens for mock users (`test_playground` lane), the
`/api/livekit/voice-session` routes and the starter kit's UI packages.

## 2. What exists on the new side

- **Foundation branch** (`feat/ui-foundation-on-control-plane`, base of the other UI branches): the earlier chat pages were
  imported verbatim into a staging copy under `ui/import/`, among them 18 chat components and 13 chat lib files. No route
  used them and no branch has a `chat` route. The folder is deleted since (see `ui-independence.md`): the
  playground is written against `~/components/ui` and `~/components/app`, with the earlier files read in their own repository.
- **Agents UI** (`feat/ui-agents`) and Agents API (`feat/agents`: `agents.proto` with list, get, versions, create,
  update, duplicate, delete) are on branches, not on `main`. `main` has the accounts, models and platform services.
- **Conversation access:** `Accounts.IssueConversationToken` (`POST /api/v1/accounts/{account_id}/conversation-token`)
  returns a short-lived bearer token and the participant id.
- **Browser protocol client:** `apps/web/src/lib/robocop.ts` is a minimal SSE client (stream, frames). It has no send,
  resume, obligations, capabilities or lane.
- **Voice:** the voice gateway starts a call with `POST /v1/sessions` (`conversation_id`, `robotelos_token`, `language`)
  and returns the LiveKit URL, room and a user token. A person who has only the room speaks the protocol over the
  data-channel lane (built in Go; no browser side yet). A client reports `capabilities.ui.surfaces` so the server
  sends widgets or text.
- **Desktop console** (`apps/console`, Wails): a developer tool that already starts text and voice sessions against
  the local stack. It is the working reference, not the product UI.
- **Test stack:** `make voice-up` (LiveKit, mock Robotelos server, fake speech, gateway, caller) and `robotelos dev up`
  (PostgreSQL, real gateway).

## 3. What changes, and what does not

| In the earlier web UI | In the new UI |
|---|---|
| Supabase session | the opaque session the UI already has; Next.js route handlers and server actions |
| AI-SDK chat to the agent runtime | **RoboCoP** from the browser (WebSocket or SSE): conversation, journal with cursors, obligations, A2UI surfaces |
| Mock user and simulation token | decision D3 below |
| `/api/livekit/voice-session` | a Next.js route that calls `IssueConversationToken`, then the gateway's `POST /v1/sessions` |
| LiveKit transcription for the transcript | the conversation journal is the transcript (the call is only a transport) |
| Widgets only in the page | the same A2UI surface by SSE/WebSocket, or **over the data-channel lane** when the person is in a call |
| starter-kit components | whatever the foundation branch settled on; provenance of every copied file is checked (ADR 0012 forbids copying restricted starter-kit source) |

Kept as they are: layout, the config bar, thread sidebar, internals drawer and comparison view, as far as the new
APIs can feed them.

## 4. Slices

Each slice is one pull request with Playwright coverage and runs on the stack of section 5.

**P0 Alignment (no code).** Agree the base branch and ownership with the web UI session (D1), settle D2 to
D5, and add the playground to `web-ui-status.md` after "Agents".

**P1 Text playground, single agent.** Route `workspace/[account]/chat`. A server action issues the conversation
token. A typed browser RoboCoP client replaces `robocop.ts`: initialize with capabilities, create or open a conversation
with the chosen agent, send, snapshot and resume from the cursor, answer obligations, `update_capabilities`. Messages
render from the journal; A2UI surfaces render with the existing generative-UI renderer, with the text fallback when
the page reports it cannot render. Thread list from the conversation list. *Done when:* a person picks an agent, sends
a message, taps a choice, reloads the page and sees the same conversation. Test: Playwright against the real stack
(`scripts/ui-e2e.ps1`, which starts the gateway with the mock agent; `e2e/playground/playground.live.spec.ts` passes there), plus a protocol
conformance test of the TypeScript client against the gateway (`ROBOTELOS_E2E_CONFORMANCE=1` with the same script).

**P2 Config bar and inside view.** Agent and version from the Agents API, channel (sets the channel and caller class
the conversation records), the protocol log as the internals drawer first, then the Operation ledger and run state
when the Control API serves them. Customer-safe timeline from the conversation's public events.

**P3 Voice, single agent.** Route `chat/voice`, behind a feature flag. The Next.js route starts the gateway session
and returns the join data; the browser joins with `livekit-client` and the LiveKit React components. The
**TypeScript lane** (same framing as `protocol/transport/lane`, shared test vectors, same capability report) carries
widgets and taps over the data channel; the page also follows the conversation by SSE for the transcript, so a tap
answered by voice appears in both. Hang up and call again keep the conversation (the room closes, the work does
not). Local models by default (D6). *Done when:* a person speaks, hears the answer, sees a widget, taps it, and the
conversation shows `source: ui`; saying the option shows `source: voice`.

**P4 Testing features.** Comparison mode (two versions, one input; two conversations driven in parallel). "Save as
test": a conversation becomes an eval spec of the e2e suite (the plan's "specs from real conversations") instead of
the earlier test dataset format. Saga link when the goal and run views exist.

**P5 Rooms and phone: not planned.** Several simulated participants in one room and the IMS SIP lab phone depend on
multi-participant rooms and an operator lab. Revisit when those exist. The multi-user case is covered earlier by the
eval personas.

**P6 Manual test stack.** `make playground-up`: the local stack of `robotelos dev up`, the LiveKit server, the voice
gateway with the chosen inference profile, and the UI dev server; seeded accounts, one agent per scenario kind
(echo, choice, booking) and a README with a ten minute walkthrough. Playwright runs the same stack in CI with fake
speech and a fake microphone for the voice route.

## 5. Dependencies and order

P1 needs the Agents API and the agent picker (`feat/agents`, `feat/ui-agents`) or, as a stop gap, a fixed agent id from
configuration. P3 needs P1 and the TypeScript lane. P4 needs P1. The TypeScript lane and the browser RoboCoP client are the
new engineering; the rest is rewiring.

## 6. Risks

- **Provenance.** The imported chat code uses starter-kit packages and the earlier runtime hooks. Each file is reviewed before
  it is used; what cannot be reused is rewritten.
- **Two UIs in motion.** Four UI branches change the same tree. The playground starts on the branch the
  web UI session names (D1) and lands in small pull requests.
- **Browser audio is not covered by Go tests.** The TypeScript lane is tested with shared vectors and in Playwright;
  real microphone behavior is a manual check (that is what the playground is for).
- **The agent behind a conversation.** The mock agent proves the transport; a goal agent answers only when a
  deployment serves it (D2).

## 7. Decisions

Decided by the owner on 2026-11-19:

- **D1 Base and ownership: ok.** A separate worktree on the foundation branch (`feat/ui-foundation-on-control-plane`), one route and its tests per pull request; the web UI session owns the shared layout and navigation.
- **D2 Which agent answers: only agents that are deployed are shown.** The agent picker lists the agents that have a rollout in at least one environment (the reading of the Deployments board); a draft with no deployment is not offered. A development stack whose Control API serves no agents yet can name its agents with `NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS`; the page says so when it does.
- **D3 Simulating a person: first as the signed-in member.** Simulated personas follow with the eval personas.
- **D4 Comparison mode and datasets: ok**, in P4 after P3.
- **D5 IMS phone and rooms: left out for now.**
- **D6 Voice stack for manual runs:** open; the recommendation (the profile switch of the plan, local models by default) stands until P3.

## 8. Status

- **P1 (text, one agent): built on `feat/ui-playground-text`** (pull request against the foundation branch). A typed RoboCoP client for the browser (`ui/lib/robocop`: SSE transport, view reducer, projection, resume after a dropped stream, rebuild after a gap, commands, a choice answered against the version seen, `update_capabilities`), the `/robocop` proxy of the Next.js server (stream and rpc only, bearer token only, no cookie), the A2UI renderer for the surfaces the server builds (an action that is not an answer to an obligation is not an action), and the page `workspace/[account]/chat` with agent picker, thread list kept in this browser, widgets switch, and the conversation in the address (`?c=`) so a reload comes back to it. The protocol server takes the control plane's conversation tokens (`--jwt-secret-file`). Tests: unit tests of each module, a contract test of the client against the real Go server through the real proxy (it found that the protocol version is `"1"`), and browser tests with the real protocol server against a stand-in Control API.
- **Not yet:** the widgets-off path against a server that handles `capabilities.ui` (it needs pull request 43); the Agents API on this branch (the picker reads agents and rollouts, which `feat/agents` and the rollout API provide); P2 to P6.
