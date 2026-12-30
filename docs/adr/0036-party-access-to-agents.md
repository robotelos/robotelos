# ADR 0036: Party access to agents

> [ADR 0060](0060-personal-connections-and-the-credential-broker.md) (Accepted, 2026-12-30) amends this: decision 9 uses one token store and one broker in the fleet, not a broker in the control plane, and members may have connections too. Its threat model is [threat-model-personal-connections.md](../architecture/threat-model-personal-connections.md); parties need a review of their own.

- **Status:** Accepted as direction, 2026-11-30 (owner decisions). The detailed design is open. Agreed are only "Agreed decisions" and the amendment of ADR 0029 that the owner confirmed (first paragraph of "Amendments and conflicts").
- **Implemented:** no. TARGET. Nothing of it is built.
- **Date:** 2026-11-30
- **Scope:** How people and organizations that are not account members use a tenant's deployed agents: identity, admission, tools, their own connections, visibility of their data, channels, limits, retention. Not the rights of Members ([ADR 0035](0035-fine-grained-authorization.md), Proposed).
- **Depends on:** ADR 0002, 0005, 0013, 0023, 0029, 0035. Touches ADR 0007, 0025, 0031, 0032.
- **Detail:** [architecture/authorization/party-access.md](../architecture/authorization/party-access.md) (PROPOSED design: flows, enforcement, threats, slices, tests). Token exchange for gateway end users: [architecture/design-gateway-token-exchange.md](../architecture/design-gateway-token-exchange.md) (TARGET).

## In short

**Problem.** Tenants deploy agents that people who are not account members use, such as customers on a phone line. Only members could get a conversation token.

**Options.**

- Make parties account members
- Parties as their own principals under one tenant

**Decision.** A party is a person or organization under exactly one tenant, never automatically a member. Its identity comes from the tenant's system by token exchange, it may invoke an agent through the agent's audience, and it sees only its own conversations. This is accepted as direction.

## Context

Tenants define and deploy agents that others use. Today only account members get a conversation token (`runtime/controlplane/internal/conversationaccess/issuer.go:85-87`; code claim carried over from the [authorization analysis](../architecture/authorization/README.md), gap G16). The [PRD](../PRD.md) (section 2) already names the persona "Customer or represented party".

**Member** means a person with a membership in the account (builders are Members). **Party** is defined below. The term Party is taken from TM Forum and kept deliberately.

## Agreed decisions (owner, 2026-11-30)

1. **Party.** A person or an organization, under exactly one tenant, never automatically an account member.
2. **Identity** comes from the tenant's system by token exchange. Robotelos stores no passwords for parties.
3. **Invoke right.** For parties it is an audience per deployed agent; no row is stored per party and agent. ADR 0035's `agents.invoke` is the permission for Members; the audience is how parties are admitted.
4. **Own integrations.** Parties will have their own third-party integrations, chosen from a per-agent catalog that the tenant sets. No arbitrary services.
5. **Tool classification.** *shared* (tenant credential, same for all); *party-filtered* (the platform passes a signed party id and the tool filters; the tenant vouches, Robotelos cannot verify); *acts as party* (the party's connection); *unclassified* is blocked for parties and is the default. The model never chooses the party. The party's sign-in token is never passed to a tool. For now, EVERY write or send action needs the party's confirmation. An open option, mentioned by the owner and not rejected, NOT agreed: the tenant may later mark individual actions harmless. At identifier level there are no writes (decision 7). Inferred, to be confirmed by the owner, NOT agreed: unknown or withheld numbers get no writes either (from "shared only" and their lower trust). So write or send through a shared tool is blocked for both, and needs confirmation when logged in.
6. **Visibility.** A party sees only conversations it takes part in. Members see operational data by default. Reading transcripts needs its own right, and every access is logged with person and reason. A Member who takes over a conversation is a visible participant. Builders see test parties fully. A second row level security layer per party is added; its performance is to be measured.
7. **Phone and messenger.** A channel service is its own principal; the account comes from the channel configuration. Two assurance levels: *channel identifier* and *logged in*. Step-up is a login link (no Robotelos PIN or password). Agreed 2026-11-30, all together: a conversation is upgraded only if the signed-in party already owns the channel identifier; the link goes only to that identifier; and after sign-in a code is shown that must be entered in the same call or chat. The owner was told that a residual risk remains: someone is talked into passing on the code. At identifier level: shared tools; party-filtered reads only if the tenant allows it per tool; no writes; never acts-as-party. Unknown or withheld number: shared only. Audience and tool release state a minimum level.
8. **Party records.** A party is created automatically at its first exchange (the tenant may disable this); an unknown caller is a provisional party. An identity belongs to exactly one party per tenant. Identities are linked only with proof by the party or through the tenant backend API (audited), never because e-mail or phone match. Agreed 2026-11-30: the first linking of a number starts in the party's app, no longer in the running call (this changes the earlier in-call linking of this decision). Consequence: a first-time caller cannot upgrade mid-call. That first linking needs proof of control of the identifier. Linking through the tenant backend API stays. At identifier level no earlier conversation content is available. Provisional history is not carried over. The tenant can unlink.
9. **Party connections.** Robotelos keeps the party's refresh token for a service it connects, with explicit consent that also covers absence, bounded in time and revocable. It is encrypted per account and party, opened only by a control-plane broker at call time, never visible to model, builders, runtime or tool processes, and checked on every call. Otherwise the task waits and the party is asked. There is never a fallback to the tenant credential. **A real key service and an own threat model are needed before building.**
10. **Limits.** Per party (messages per minute, concurrent conversations, open background tasks, model cost and voice minutes per day), per agent audience and per tenant; a shared small pool for unknown callers; token exchange attempts per client limited before the identity provider is called. Cautious defaults are on; the tenant may adjust them, also per segment. The gateway enforces rates; the engine enforces budgets before model and tool calls. Work waits and does not fail silently. Test parties are counted separately. No billing of end customers. A budget can be overshot by one call.
11. **Organizations** only group persons (audience, shared limits, signed organization id for filtering). Only persons sign in; conversations and connections belong to a person. Sharing, organization-owned connections and organization roles are later. **If sharing or per-resource roles arrive, that re-opens the ADR 0035 decision "no OpenFGA".**
12. **Retention and erasure.** The tenant sets retention periods per data class, with defaults; provisional parties expire sooner. The tenant backend API triggers export and deletion. Deletion removes conversation content, identities, recordings, memory and connections (revoked at the provider where supported). Audit and effect records remain without content, under a pseudonym. Running tasks are cancelled first and ambiguous effects are recorded. Every new data kind must be attributable to a party. Backups and model providers are not covered automatically. Legal review is needed.

For everything manageable, CLI, MCP and web UI work the same. Only the party can give consent.

## Step-up: closed design and residual risk

A login link alone could upgrade an attacker's session: by session fixation, a forwarded link or a spoofed caller ID, the person who signs in would raise the level of a call or chat that someone else controls. The agreed conditions of decisions 7 and 8 close this by design (nothing is built or tested). **Residual risk:** someone is talked into passing on the code.

PROPOSED, not agreed: the proof of control at first linking is a code sent to the identifier; the platform checks the code entered in the call or chat, never model or conversation text.

## Amendments and conflicts

**Amendment confirmed by the owner (2026-11-30), for party connections ONLY.** Accepted [ADR 0029](0029-delegated-identity-for-engine-calls-to-the-control-api.md) decision 2 ("Robotelos stores no password and no refresh token": "no refresh token") and decision 1 ("no permanent grant") are amended: decision 9 above applies to party connections. In decision 1, the part that a prior decision is not treated as a grant changes; that the grant is checked again at use still holds. Members are unchanged. The existing ADR text is not edited; this ADR records the amendment.

Follows from the same decision, party connections only:

- [ADR 0025](0025-delegated-credentials-for-mcp-servers.md): the broker question is decided (a control-plane broker). Its decided part 1 ("no stored user credential", also refresh tokens) no longer holds for party connections, and its proposed part 3 (a broker *in the engine*) does not apply to them.
- [ADR 0007](0007-web-architecture-and-identity.md) (Proposed) decision 3 states the same rule and is touched in the same way.

**Clarification of decision 10 (owner, 2026-12-17), for token exchange limits:** the operator sets the ceiling; the tenant may adjust its limits below it, never above.

Conflicts and touched texts that still need their own amendment before the slice that depends on them:

| Text | Conflict |
|---|---|
| ADR 0023 decisions 5 and 6 | Decision 5: "A team agent is reachable by the members of the account that the rollout's selector admits". Decision 6: the directory answers "known" only if, among its conditions, the subject rule admits the principal. Neither admits a party |
| ADR 0029 decision 5 | The subject is the control-plane user id carried in the conversation token; a subject of another form is refused. A party is not a control-plane user |
| ADR 0025 decision 2 (decided, round one) | It fails closed: the call is `FAILED` with `needs_live_session` and the model continues. Decision 9 above: the task waits and the party is asked |
| PRD section 6, RLS step 3; ADR 0013 | Tenant resolved from membership at ingress; the data plane has no membership tables |
| ADR 0005, open question 3 | Asks for an own ADR for production end-user authentication. This ADR gives the direction; production details are open |
| ADR 0013, consequences | A control-plane broker makes acts-as-party calls depend on control plane availability |
| ADR 0032 | Party tokens are credentials beside its versioned ones; proposed there and not decided: a refresh is not a new version |
| ADR 0031, ADR 0004 (Proposed) | Purge and erasure. ADR 0031 covers authored versions only; conversation and ledger erasure is ADR 0004's subject |

## Proposed, NOT agreed

1. Default audience of an agent: members only.
2. The transcript right is held by owner and maintainer by default.
3. Exchange hardening taken from the TypeScript earlier version (the earlier repository): confidential client; account derived from the registered issuer, never from a claim; a 5-minute conversation token, so the gateway keeps one issuer; audience from an allowlist; rate limit before the identity provider; audit of every attempt; `jti` revocation; `real` or `test` party category set by the server.
4. Model connection owner (account or party) in the data model now, behaviour built later.
5. Confirmation of a write or send comes from an authenticated party session and is bound to the exact effect ([PRD](../PRD.md) approvals: actor, effect fingerprint, policy, expiry, one-time consumption). It never comes from model or conversation text. How to reach such a session on messenger or voice is open (open item 6). Writes of background `goal_task` work wait for it.
6. The engine's fenced `DISPATCHING` commit (ADR 0002, 0026) precedes any broker call. A broker failure before anything was sent is "not applied"; if something was possibly sent, it is `UNKNOWN`. An ambiguous token refresh (rotated refresh token) is not an effect, but may break the connection: the task waits and the party reconnects.
7. The audience is checked again at engine dispatch.

## Open items

1. The party dimension in the ADR 0029 dispatch scope (the engine calls on behalf of a party; today a subject is a control-plane user).
2. Which database holds parties (ADR 0013).
3. Consent revocation flow and what happens to waiting tasks.
4. Ledger rows (ADR 0002, 0026) must hold party references only, never content, so that deletion does not rewrite the ledger. Today they hold inputs, results and errors (ADR 0026).
5. Identity linking and just-in-time rules of the earlier version: not yet read.
6. Who may confirm on voice, and how a party's authenticated session is reached for a confirmation on messenger or voice. Whether the tenant may mark individual actions harmless (not agreed).
7. Performance of party isolation, and the scale to support.
8. Anonymous web widget: not covered.
9. How a call carries the party's access token if runtime and tool processes must not see it.
10. The earlier authorization [open questions](../architecture/authorization/README.md#12-open-questions-for-the-owner) 2 to 14, and the rest of 15, 18, 22 and 23.
11. Erasure and connection revocation while effects are `UNKNOWN`: the evidence that ADR 0029 decision 4 needs for reconciliation must stay readable.
12. Linking an identifier that another non-provisional party already holds. PROPOSED rule: the proof is refused, nothing moves silently, and only the tenant backend API can move it (audited). From a provisional party it moves after proof; earlier history is not carried over (decision 8).
13. Landlines and many VoIP numbers cannot receive a link or code, and withheld numbers have no identifier: those callers cannot step up.
14. Some messengers may restrict business-initiated messages, which would affect sending the link or code (unverified).

## Consequences

- A second kind of principal appears beside the Member: in tokens, the gateway, the engine, row level security, audit and every new data kind.
- Robotelos becomes a holder of third-party credentials for parties, a high-value target; building waits for the key service and the threat model.
- Parties' protection against other parties in party-filtered tools rests on the tenant's tool.
- Nothing here is modelled in `model.fga` or `model.fga.yaml`: **parties are not modelled yet.**

## Verification

None: nothing is built. Proposed slices, acceptance criteria and test scenarios are in the design document.
