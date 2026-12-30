# ADR 0069: Several providers carry out one capability

- **Status:** Proposed, 2026-12-30. Nothing here is accepted by the owner.
- **Implemented:** no.
- **Date:** 2026-12-30
- **Scope:** More than one MCP server per capability in the `goal_task` strategy (robotelos/robotelos#1149): booking services, and later a person's accounts for mail, calendar and documents. Not how a person connects an account, and not where a personal token may be sent ([ADR 0060](0060-personal-connections-and-the-credential-broker.md)).
- **Depends on:** ADR 0002, ADR 0058, ADR 0060.
- **Would amend:** ADR 0058 decision 1 (one server and tool per capability) and ADR 0060 decisions 3 and 4 (the kind of a connection then comes from the pin, not from the contract).

## In short

**Problem.** A person books a table through one of several booking services, or has mail with two providers. A release can name a capability only once, so only one of them can be asked.

**Options.** One agent release per provider, capability names per provider, or several pins for the same capability.

**Decision.** A release may pin a capability once per provider. Reading asks all of them, and every result says where it came from. What follows on a result goes back to that provider only. Writing without such a result goes to exactly one provider, named before the yes. After an unclear outcome no other provider is tried.

## Context

[ADR 0058](0058-a-capability-carried-out-by-an-mcp-tool.md) gives every domain one provider-neutral model and pins a server and tool per capability. A capability named twice is refused in three places: `runtime/controlplane/agents/capabilities.go`, `runtime/controlplane/releases/compile.go` and `runtime/dataplane/internal/configprovider/capabilities.go`.

Booking services list partly the same restaurants. A person's accounts do not share things: a mail in one account is not the mail in another.

## Decisions

1. **One pin per provider.** A release may name a capability several times, each time with another MCP server, in the order of preference of the release owner. Every pin keeps the mapping and the checks of ADR 0058. The plan freezes all of them. A provider has a stable id from the operator catalog, which stays when its server entry is replaced.

2. **The agent does not see providers.** The planner and the model see one capability with one contract. They never choose a server, a tool or a connection.

3. **A read asks every provider that applies.** For a person's own accounts these are the connected ones. Each call is its own operation and names its provider. A connected account whose token the provider refuses is not left out silently: the result says which account is missing, and the person is asked to connect it again (ADR 0060 decision 9). When one gives no usable answer, the result holds what the others gave and says which one is missing. When none does, the step ends as for one provider.

4. **A result names its origin.** Every item carries the provider, the provider's own identifier and, for a person's account, the provider's permanent account id (ADR 0060 decision 12). The connection is not the origin: it gets a new id when a person revokes and connects again, while the mail stays the same. The engine keeps this; it is not an input the model can write. For each result it issues an opaque handle, behind which it stores provider, listing and offer; booking takes the handle, not a restaurant's name. An adapter returns one opaque booking reference, whatever parts the provider needs. The person is told the provider too: in the answer after a booking, when they ask how it stands, and before a change or a cancel.

5. **What follows on an item goes back to its origin.** Reading details, asking for a status, changing, cancelling and answering go to the provider of the item, and only there, and for a person's account only through an active connection to the same account. (A retry of one operation keeps its connection, ADR 0060 decision 11.) A provider that is no longer pinned or connected means the step cannot run, and the person is told. It is never sent to another provider that offers the same capability. A provider pinned for booking is pinned for status and cancel too; a release can keep one for follow-ups only, and warns when open bookings would lose theirs. A test books at one of two providers, changes and cancels, and counts no call at the other.

6. **Merging is a rule of the domain.** The contract says whether items of two providers can be the same thing. For restaurants they can: name and address decide, compared without any word list, and the merged item keeps every origin. Only identity is merged: times and prices stay per origin, and a difference never removes a restaurant from the list. When in doubt the items stay apart. The question for a yes shows the address, because a wrong match books the wrong restaurant. Today's `ChooseVenues` groups by name and area and drops places whose statements differ; it has to change. Mail, events and documents are never merged.

7. **A write without an origin goes to one provider, chosen before the yes.** Booking a restaurant that two services list, or adding an event, takes the provider the person named. Else it takes one that confirms at once over one that only takes a request, one without a fee over one with a fee, and otherwise the order of decision 1. The question for a yes names it, because it receives the person's data; for a person's account it names the account address, because that is the sender. This allows no sending that is not allowed already: no contract has a send tool, and after foreign text was read nothing leaves to anyone but the model provider (ADR 0060 decision 18).

8. **No second provider on our own.** After a clear refusal another provider may be offered, with a new yes. After an unclear outcome none is, because the first may have accepted it. This is the rule of ADR 0058 decision 7 across providers. The person may still ask for another provider after being told that the first booking may exist; nothing does that on its own.

9. **A new provider for a known capability shall need no new engine (target, not true today).** Where a mapping does not suffice, its adapter is an MCP server of its own, deployed by itself, not code in the engine. Adding a provider is a catalog entry and a pin in a release. A new capability still needs a new version of the product. Today the engine reads its allowed MCP addresses at start, only `calendar.busy` is carried out by a tool on main, and a pin must name the exact contract version. To meet this, the catalog and the allowed addresses reload while the engine runs (or adapters sit behind one fixed address), and an engine accepts two contract versions during an upgrade.

10. **The person is not shown duplicates.** A list shows a merged restaurant once. It says which providers differ only where that matters for the choice, such as confirmation at once or a fee.

11. **Every provider call is visible.** Each call is a child span of its operation with capability, provider and outcome; a search has one span per provider, and the trace context goes to an adapter in the MCP `_meta` field. Metrics count the calls and their duration by capability, provider and outcome (ok, refused, not sent, unreadable, timeout, unknown). The provider label is the id of the operator catalog, anything else is `other`. This is an exception, for that label only, to the rule of [observability.md](../architecture/observability.md) that no server name is a metric attribute. Account, person, server, tool, restaurant and booking are never labels. One dashboard in Grafana shows calls, errors, duration and `UNKNOWN` by provider, with an alert on any unknown write. The ledger, not telemetry, is the record of what was sent where.

12. **A provider reaches an agent only by a deliberate rollout, in three steps.** The operator deploys the adapter, which has its own version and rollout. The operator enters the provider in the catalog of the fleet: stable id, address, issuer and the references of the credentials. A release of the agent pins it, and is rolled out and rolled back like every release. Nothing a server offers appears by itself. A release that pins a provider which the target fleet does not have, or whose credentials are missing or refused, is refused before it serves (the readiness check of FR-121), not at the first call. The catalog is also what allows the engine or the gateway to connect to an address at all; it says nothing about what an agent may do. A change of the catalog takes effect without a restart (target).

## Consequences

- Until the engine reads agent releases (robotelos/robotelos#1071), pins work in tests only.
- The release format changes, and with it the frozen plan and the ledger, which must record the provider of every operation.
- A search costs one call per provider, and its time is that of the slowest one. A time limit per provider is needed.
- Two entries for one restaurant remain possible when the providers write name or address differently.
- A provider offers what it offers: a feature only one has stays unusable until the neutral model grows (ADR 0058).

## Alternatives considered

- **One capability per provider** (`restaurant.reserve.thefork`). Every provider would add to what the planner reads, and the planner would have to know which provider lists which restaurant.
- **One agent release per provider.** A person would have to know which service lists a restaurant before asking.
- **One server in front of all providers.** It would hide the origin from the ledger, and it could not hold a person's own tokens (ADR 0060).

## What is real

Booking services admit partners by approval, so none of this can be tried without one.

Booking services with their own interfaces exist; this design was compared with public descriptions of TheFork and OpenTable only, and no account was tried. No service gives an identifier that two of them share, which is why decision 6 compares name and address. No public interface of DISH was found. Nothing of this ADR is built.

## Open questions

- Whether booking services offer a search across restaurants to partners at all. The public descriptions read so far show booking per known restaurant, so a search may need a directory of its own. Partner terms on showing competitors together are not checked.
- Parallel reads carry no data about the guest; how long a booking keeps name and phone follows ADR 0066 and is not yet written down.
- A search multiplies calls against a partner's shared rate limit.
- How a person says which account or service to use ("from the work mail"), and where a lasting preference is kept.
- Who sets the order of decision 1 for a person's accounts: the release owner or the person.
- How long a merged search waits for a slow provider.
- How a person's account is translated where a mapping does not suffice or the provider has only REST. A server of ours may not get such a token today (ADR 0060). [ADR 0070](0070-adapters-never-hold-a-provider-credential.md) proposes a way.
