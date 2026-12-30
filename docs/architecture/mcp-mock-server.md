# The mock MCP server (robotelos-mcpmock)

`robotelos-mcpmock` stands in for a customer's MCP server in tests. It serves the six built-in tools of
`mcpmock` (`echo`, `add`, `list-personas`, `fail`, `slow`, `big`) on `/mcp` (Streamable HTTP) and
`/sse` (SSE), with `/health`. It adds the authentication a customer's server has, TLS off loopback, and extra tools and
answers from a fixture file. Issue robotelos/robotelos#528.

It is **test tooling, not a production MCP server**. It has no database mode: that stays in the test build
`runtime/cmd/mcpmock`, which is never released (a test in `internal/architecture` checks that the released binary links
no database code). It is released (issue 529, see "Download" below); the installers install it with `--tools` (`-Tools` on Windows; issue 530), see "Download".

Code: `cmd/robotelos-mcpmock` (main), `mcpmock/app` (configuration, authentication, fixture file),
`mcpmock` (the server).

## Download

- **Archive:** every release and snapshot pre-release on GitHub is configured to carry `robotelos-tools_<version>_<os>_<arch>`
  (`.tar.gz`, `.zip` on Windows; linux, darwin and windows on amd64 and arm64). It holds `robotelos-mcpmock`,
  `robotelos-chat`, `LICENSE` and the third-party license texts. Check it against the signed `checksums.txt` of the
  release as `MAINTAINERS.md` describes for the other archives, or install it with the CLI installer's `--tools`
  (`-Tools`), which requires cosign and verifies the archive itself (README, "Install the CLI").
- **Image:** `ghcr.io/robotelos/robotelos-mcpmock:<version>` (linux/amd64 and linux/arm64; snapshots also at `:main`).
  The image sets no environment, so its default address `127.0.0.1:3030` is the loopback of the container: to reach it
  from outside, set `ROBOTELOS_MCPMOCK_ADDR=0.0.0.0:3030` and an authentication mode with its credential file and TLS
  files mounted. `ROBOTELOS_MCPMOCK_AUTH=none` off loopback is refused (the release smoke test checks that). The package
  is private until the owner makes it public after its first push (MAINTAINERS.md).
- **From source:** `go build ./cmd/robotelos-mcpmock`.

## Settings

The environment configures the server; there is no configuration file and no command-line argument except
`--version` and `--help`. Every setting is checked at startup; a wrong one stops the start with exit status 2 and an
error that names it (ADR 0045).

| Variable | Default | Meaning |
|---|---|---|
| `ROBOTELOS_MCPMOCK_ADDR` | `127.0.0.1:3030` | Listen address, `host:port` |
| `ROBOTELOS_MCPMOCK_AUTH` | `api_key` | `none`, `api_key` or `basic` |
| `ROBOTELOS_MCPMOCK_API_KEY_HEADER` | `X-API-Key` | Header that carries the key (`api_key` only): 1 to 64 letters, digits and hyphens, as the platform requires |
| `ROBOTELOS_MCPMOCK_BASIC_USERNAME` | none | User name (`basic` only, required, no colon) |
| `ROBOTELOS_MCPMOCK_CREDENTIAL_FILE` | none | File that holds the secret (required for `api_key` and `basic`) |
| `ROBOTELOS_MCPMOCK_TLS_CERT_FILE`, `ROBOTELOS_MCPMOCK_TLS_KEY_FILE` | none | Certificate and key, set together; required unless the address is loopback |
| `ROBOTELOS_MCPMOCK_FIXTURES_FILE` | none | Fixture file, `.json`, `.yaml` or `.yml` |

## Authentication

- `api_key`: a request carries the key, unprefixed, in the configured header, once.
- `basic`: a request carries `Authorization: Basic base64(username:password)`.
- `none`: no credential. Accepted only when the address is loopback; otherwise the start fails.

Authentication is required by default: `api_key` without a credential file does not start. Every method on every path
except `/health` needs the credential; without it the answer is `401` with the body `unauthorized`, before the request
body is read (in `basic` mode with `WWW-Authenticate: Basic realm="robotelos-mcpmock"`). The comparison is in constant
time. `/health` answers `{"status":"ok"}` without a credential.

The start also fails when settings contradict each other: a setting of another mode (for example the key header with
`basic`, or the user name with `api_key`), a credential file with `none`, or a colon in the user name. A request that
carries the key header twice is refused with `401`.

**The credential file** holds the secret alone: the api key, or the password. One line of text, at most 4096 bytes;
whitespace around it, such as the trailing newline, is trimmed, as the platform trims a credential. An empty file, a
second line or a longer value stops the start. The secret is never an environment variable or an argument, and it is
in no log line and no error. A refused request is logged with method and path only; no request header is logged.

**TLS**: off loopback the server needs certificate and key files, the same rule as `robotelos-mcp-server`. On loopback
it may serve plain HTTP.

## Fixture file

The file declares extra tools and the answers to calls of them. It is checked at startup: unknown fields, a second
YAML document or data after the JSON value, more than 1 MiB, a tool that is not declared, a built-in tool name, a
duplicate fixture or a delay outside 0 to 30 seconds stop the start with an error that names the file and the field
(for example `fixtures[1].delay`). The built-in tools stay.

- `tools[]`: `name` (letters, digits, `_`, `-`, `.`), `description` (optional), `input_schema` (optional JSON Schema;
  its `type` must be `object`; default `{"type":"object"}`).
- `fixtures[]`: `tool` (a tool of this file), `input` (the arguments the call must carry; matched as canonical JSON,
  absent means `{}`), `behavior`, `text`, `structured_content` (an object, optional; not for a `refusal`), `is_error`,
  `delay` (a duration such as `250ms`; the answer waits for it,
  and a call cancelled during the wait has no effect).
- `behavior`: `result` answers with `text` (as an error result when `is_error` is true); `refusal` answers with an
  error result carrying `text`; `lost_answer` applies the call once and loses the first answer, so the platform's
  client sees an unknown outcome (`UNKNOWN`, issue #405); a repeat with the same idempotency key gets the first answer.
  `lost_answer` needs `/mcp`.
- `structured_content` is what a program reads, for example a booking number. A capability that a tool carries out reads
  nothing else of an answer ([ADR 0058](../adr/0058-a-capability-carried-out-by-an-mcp-tool.md)), so its fixtures need it.
- `events[]`: `name`, `tool`, `input` (optional; absent means any input), `after_calls` (1 or more), `flips` (another
  tool) and `to` (the new answer: `behavior` `result` or `refusal`, `text`, `structured_content`, `is_error`, `delay`).
  After that many applied calls of `tool`, every call of `flips` that has a fixture gets `to`. The count starts at zero with
  each start of the server and is shared by all its clients.

A call of a declared tool whose input has no fixture is a protocol error `fixture_not_found`.

JSON:

```json
{
  "tools": [
    {"name": "book_table", "description": "Book a table.",
     "input_schema": {"type": "object", "properties": {"party": {"type": "integer"}}}}
  ],
  "fixtures": [
    {"tool": "book_table", "input": {"party": 2}, "behavior": "result", "text": "booked #1"},
    {"tool": "book_table", "input": {"party": 9}, "behavior": "refusal", "text": "fully booked", "delay": "250ms"},
    {"tool": "book_table", "input": {"party": 4}, "behavior": "lost_answer", "text": "booked #2"}
  ]
}
```

YAML:

```yaml
tools:
  - name: book_table
    description: Book a table.
    input_schema:
      type: object
      properties:
        party: {type: integer}
fixtures:
  - tool: book_table
    input: {party: 2}
    behavior: result
    text: "booked #1"
```

A restaurant that cancels after the booking, seen through a second tool:

```yaml
tools:
  - name: book_table
  - name: booking_status
fixtures:
  - tool: book_table
    input: {party: 2}
    behavior: result
    structured_content: {booking: R-1, state: booked}
  - tool: booking_status
    input: {booking: R-1}
    behavior: result
    structured_content: {booking: R-1, state: booked}
events:
  - name: the restaurant cancels
    tool: book_table
    after_calls: 1
    flips: booking_status
    to:
      behavior: result
      structured_content: {booking: R-1, state: cancelled}
```

## Register the mock as an MCP server binding

Point a binding at the mock and give it the same secret (see [mcp-servers-slice.md](mcp-servers-slice.md)):

- URL: `https://<host>:<port>/mcp` with transport Streamable HTTP, or `.../sse` with transport SSE.
- Auth type `api_key` with the header in the auth config when it is not `X-API-Key`, and the key as the binding's
  credential; or auth type `basic_auth` with `username` in the auth config and the password as the credential; or
  `none` for a mock on loopback.
- The credential is set through the credential intake (`robotelos mcp-server binding set-credential` with
  `--credential-file`), never as an argument.

The platform's MCP client calls only https URLs on public addresses by default. A mock on a private address or on
plain HTTP is reachable only when the operator opens it with `ROBOTELOS_MCP_EGRESS_ALLOW` and
`ROBOTELOS_MCP_EGRESS_ALLOW_HTTP=true` on the control plane, which is for a development or test setup.
