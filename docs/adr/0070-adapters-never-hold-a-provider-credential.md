# ADR 0070: An adapter never holds a provider credential

- **Status:** Proposed, 2026-12-30. Nothing here is accepted by the owner. It would amend ADR 0060.
- **Implemented:** no.
- **Date:** 2026-12-30
- **Scope:** Adapters, that is servers of Robotelos or of a third party that translate a capability into a provider's interface, and how their requests to the provider get the credential (robotelos/robotelos#1149, #947). Not a provider's own MCP server, not model keys.
- **Depends on:** ADR 0058, ADR 0060, ADR 0069.

## In short

**Problem.** An adapter needs a person's token or the operator's partner key to call a provider. A server that receives it can keep it or pass it on. ADR 0060 therefore admits only a server of the token's issuer, so no adapter may stand in front of Gmail.

**Options.** Hand the token to the adapter, translate inside the broker, or let the adapter call the provider through a gateway that attaches the token.

**Decision.** The adapter gets a ticket for one operation and no credential. Its requests to the provider go through a gateway, which reads from the ticket whose credential to use, checks the request and attaches the token. The adapter has no other way out.

## Context

[ADR 0060](0060-personal-connections-and-the-credential-broker.md) lets only the broker open a stored token. The broker calls the pinned tool itself and sends the access token with the call to one paired server. That server holds the token until it expires, which is why the catalog admits only a server run by the issuer, or a token valid for that server alone (threat T11). The same ADR names, as a later decision, that isolated code asks the broker with a token that is valid for one operation.

Providers that offer only their own HTTP interface, booking services among them, need an adapter.

## Decisions

1. **An adapter receives no credential of a provider**, neither a person's token nor the operator's partner key.

2. **The broker gives it a ticket per operation.** The ticket is bound to account, principal, connection, operation, one provider origin, the methods and paths that the capability needs, and a short life. A ticket for writing allows the ordered requests the catalog lists, each once, and the catalog marks the one that commits (a booking may lock a time first). Where the credential is the operator's partner key, which opens every customer's bookings, the ticket also names the restaurant and the booking reference the engine holds, and the gateway matches them against the path. Origin, methods and paths, the query included, come from the operator catalog only, never from a release or an adapter. A ticket is a secret too: it is bound to the one adapter that the gateway authenticates, so that another adapter cannot use a stolen one.

3. **The gateway attaches the credential.** The adapter sends its provider requests to the gateway with the ticket. On every request the gateway resolves the ticket, checks connection, membership and consent again (ADR 0060 decision 8), checks origin, method and path, attaches the token and forwards the request over TLS. A token the provider refuses is dropped and not retried in place; a retry of the operation keeps its connection (ADR 0060 decision 11). Redirects are not followed. An answer that repeats the credential, plain or encoded, is withheld; this check catches an echo and is no guarantee. Endpoints of a provider that hand out tokens are never allowed paths. The adapter cannot name a person, a connection or an origin. The gateway drops the adapter's own credential, cookie, host and method-override headers, normalizes a path before matching it, allows no batch endpoint and removes cookies from answers. The ticket is not the token with which the engine calls the adapter, and it appears in no tool argument, ledger row or log.

4. **The gateway is the only way out.** A network rule lets an adapter reach the gateway and nothing else. Until that rule is enforced, this ADR protects against mistakes and not against a hostile adapter; no real account is used behind a third-party adapter before it is.

5. **A provider's own MCP server is unchanged.** It gets the token from the broker as ADR 0060 decides. For an adapter behind the gateway the catalog rule of threat T11 is met for the token, which it never receives. It still sees the data: the catalog names who operates an adapter, a person's consent names them, and a new operator asks again. Until that exists, only adapters of the installation handle personal accounts.

6. **The gateway records whether a writing request left.** If the committing request left and no answer came back, the outcome is `UNKNOWN` and nothing is sent again (ADR 0002).

7. **The gateway belongs to the broker's trust zone** and runs outside the engine process before real accounts (ADR 0060, Gate B).

8. **One trace across broker, adapter and gateway, and the gateway is the witness.** The gateway takes the parent of its span from the ticket, not from the adapter. It records provider, method, path template, status class, duration, size and whether the committing request left, and counts refusals by reason; a refused origin, path or ticket raises an alert. No trace context goes to a provider unless the catalog allows it. Never recorded: tokens, tickets, keys, headers, queries, full paths, bodies, guest data or an error text of an adapter or provider. A provider's own request id is kept with the operation in the ledger, not in telemetry. An adapter of a third party exports no telemetry of its own at first; an adapter of the installation may, to the collector the network rule then also allows.

9. **A provider may need a credential of the installation as well as the person's.** The installation is the client of the provider (ADR 0060 decision 12): a client id with secret, key or certificate, or a token got with them, alone or next to the person's token. The catalog entry says which credentials a provider needs and where each goes. Their values are fleet secrets, only referenced by the catalog, never in a release or an adapter. The gateway attaches them like a person's token. They are delivered, rotated and revoked like other fleet secrets, without a release and without a restart.

## Consequences

- One adapter cannot reach another person's account by mistake: it has nothing to choose with.
- The adapter still sees the data, and within the life of its ticket it can read more than was asked, within the allowed methods and paths.
- The body of a request is not checked, so an adapter can book something other than what was approved. An adapter can also keep one person's data and return it to another, so an adapter that is not trusted needs an instance per account.
- An adapter must be able to send its requests to the gateway. A provider that wants each request signed needs support in the gateway.
- One more component on the path of a call, with its own availability and tests.

## Alternatives considered

- **Hand the token to the adapter.** Simple. It is what ADR 0060 refuses for any server but the issuer's.
- **Translate inside the broker process.** No further server sees the token. Provider code then runs in the most trusted process, and a new provider means a new rollout of it.
- **A gateway that opens the adapter's own TLS connections and swaps a placeholder token.** The adapter needs no change, but has to trust a certificate authority of the installation.

- **Token exchange or sender-constrained tokens.** They need the provider's cooperation and do not replace the gateway.

A close precedent is [Fly's tokenizer](https://github.com/superfly/tokenizer): a proxy that opens a sealed secret for an authenticated client and an allowed host.

## What is real

Meta describes for its agent Muse that connectors see only a placeholder token, which a control point at the network boundary replaces after checking the request ([Meta's post](https://muse.ai/blog/security-and-safety-for-ai-agents-our-approach-with-muse)). That is Meta's claim and not verified here. Anthropic and AWS describe gateways that keep credentials from the agent while the called service still receives them. Nothing of this ADR is built: personal connections are stored (robotelos/robotelos#946), and no gateway exists.

## Open questions

- Explicit gateway address or the placeholder variant.
- Whether the gateway is a new component or a duty of the broker process.
- Whether an adapter of the installation itself may be exempted.
- Whether to build only for adapters of the installation first. Recommended: yes; third-party adapters and request signing come later.
