# Robotelos protocol console

A desktop GUI (Wails v2 with React and TypeScript) for trying the conversation protocol by hand. Every tab is an independent client with
its own connection, over WebSocket, gRPC or HTTP+SSE. By default it talks to the real gateway of `robotelos dev up` (PostgreSQL, the production code), as Alice or Bob. With `CONSOLE_EMBEDDED=1` it starts an embedded server with a mock agent on free local ports instead, which needs no Docker. It is a development tool, not a product UI.

Things to try:

- Connect **Alice over WebSocket** and **Alice over gRPC**, create a conversation in one tab, open it in the other (the conversation list
  is shared), and watch both tabs receive the same events. Tick *side by side* to see both at once.
- Press **Reconnect** in one tab while the other tab sends: the reconnecting tab resumes from its cursor and catches up.
- Connect **Bob** and try to open Alice's conversation: it is refused as unknown (several users per conversation is a later slice).
- Press **Demo: Alice on two devices**: it opens Alice on WebSocket and Alice on gRPC side by side in one conversation, with a banner that shows both are at the same sequence number.
- Send `run ls -la`: the mock agent asks for approval, both tabs show an A2UI card with Approve and Reject, and a click in either tab answers it; the other tab shows the answered card. Untick *render A2UI* to see the plain-text fallback instead.
- Pick the *flaky agent* and send `boom` to see a failed outcome. Open *Protocol log* to see the raw events.

## Management view

The **Management** tab is a dashboard of the control plane, in the manner of Argo CD's application list: which agent runs which
version in which environment (dev, stg, prod), whether the fleets already run it (**Synced**, **OutOfSync**, **Unknown**) and whether
it works (**Healthy**, **Progressing**, **Degraded**). The two answers are kept apart: a release can be synced and degraded, or healthy
and not yet up to date. One dot per fleet shows which fleets have caught up. Open an agent to see the fleets that are behind, deploy a
version, roll back, publish a draft and ask for a promotion. *Promotions* approves or rejects (approved is not done: the state follows
the fleets). *Fleets* shows fleets and their runtime pools to platform administrators; connect without an account id for that.

It reads the Platform API (gRPC) with a bearer token that stays in memory, never on disk. The logic is in the `platform` package
(`platform.Compare`, `Client.Overview`), which the CLI and an MCP server can use as well; `control.go` only maps it for the window.
The view refreshes every 3 s while *live* is ticked and says how old its reading is. There is no streaming from the control plane yet
(ADR 0015), so this is polling.

Try it with a real control plane (needs Docker; PostgreSQL runs in a container, with the reconciler, three fleets and seeded agents):

```sh
make demo-control-plane        # prints ROBOTELOS_DEMO_READY addr=... account=... owner_token=... admin_token=...
cd apps/console && wails dev   # then open the Management tab and connect with those values
```

`us-dev` is cut off after the first deployment, so `support` shows OutOfSync; `eu-prod` runs no agent, so prod stays Unknown; `research`
is behind its latest version and `triage` is deployed nowhere. The tokens only work against that demo server.

## Run

Start the local stack first (needs Docker); it writes the users Alice and Bob, each with an account of their own, to `~/.robotelos/dev/users.json`:

```sh
robotelos dev up
```

The release build serves the mock agent only; the goal agent with the sandbox of the table and the taxi (`ROBOTELOS_GATEWAY_AGENT=goal`) needs a build with `go build -tags devtools ./runtime/cmd/robotelos`.

The console reads that file. `CONSOLE_SERVER` (default `http://127.0.0.1:8787`), `CONSOLE_GRPC` (default `127.0.0.1:8788`) and `CONSOLE_STATE_DIR` point it elsewhere. If the stack is not running, the window says so.

Prerequisites: Go, Node.js and the Wails CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`, then `wails doctor`).
On Windows the WebView2 runtime is needed (preinstalled on Windows 11).

```sh
cd apps/console
wails dev      # hot reload
wails build    # build/bin/console.exe
```

**Browser end-to-end tests** (Playwright) drive the real app, with the Go hub and the embedded server, through the page that `wails dev` serves on http://localhost:34115. They do not test the native window.

```sh
cd apps/console/e2e
npm install
npx playwright install chromium
npx playwright test        # starts `wails dev` itself, or reuses a running one
```

The management scenarios are in `e2e/tests/management.spec.ts`. They need the demo control plane above and skip without it:

```sh
ROBOTELOS_DEMO_ACCOUNT=<account> ROBOTELOS_DEMO_OWNER_TOKEN=<owner_token> ROBOTELOS_DEMO_ADMIN_TOKEN=<admin_token> npx playwright test management
# PW_CHROMIUM_PATH=/path/to/chromium uses a browser you already have instead of Playwright's download
```

`go test ./...` in this directory tests the Go hub against the embedded server without a window, and the management bindings against a fake Platform API (`control_test.go`). `go test -tags live -run TestLiveStack .` runs the same checks against the running `robotelos dev up` (Alice on WebSocket and gRPC, and Bob who must not see her conversation). `npm test` in `frontend` runs the pure logic of the view (`management/status.ts`). The Playwright tests set `CONSOLE_EMBEDDED=1`. The root Go test command also covers the headless console. `wails build` and `wails dev` use the `console` build tag from `wails.json`. GUI builds on Linux need GTK and WebKit packages.

## Layout

- `control.go`: the management bindings (`Control`); `frontend/src/management`: the management view; `frontend/src/Shell.tsx`: the tabs.
- `hub.go`: sessions, subscriptions and the view model; every exported method is callable from the frontend.
- `live.go`: the address and users of the local stack of `robotelos dev up`.
- `embedded.go`: the embedded server (WebSocket and SSE on one port, gRPC on another, demo users `demo-alice` and `demo-bob`), for tests and `CONSOLE_EMBEDDED=1`.
- `frontend/src`: React UI. `frontend/wailsjs` is generated by Wails (`wails generate module`).
- `build/`: icons and installer assets from the Wails template.
