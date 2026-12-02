/**
 * Team vs personal ownership for agents, prompts, personalities, MCP connections, etc.
 * Prefer enum members over raw strings so checks stay aligned with stored values.
 */
export enum WorkspaceScope {
  Team = 'team',
  Personal = 'personal',
}

/** Map DB `scope` text to enum (defaults to team). */
export function workspaceScopeFromDb(
  value: string | null | undefined,
): WorkspaceScope {
  return value === WorkspaceScope.Personal
    ? WorkspaceScope.Personal
    : WorkspaceScope.Team;
}

export function assertWorkspaceScopeOwner(
  scope: WorkspaceScope,
  ownerUserId: string | null | undefined,
): void {
  if (scope === WorkspaceScope.Personal && !ownerUserId) {
    throw new Error('Personal workspace-scoped records require ownerUserId');
  }
  if (scope === WorkspaceScope.Team && ownerUserId) {
    throw new Error('Team workspace-scoped records must not have ownerUserId');
  }
}

export function ownerUserIdForWorkspaceScope(
  scope: WorkspaceScope,
  actorId: string,
): string | null {
  return scope === WorkspaceScope.Personal ? actorId : null;
}

export function resolveWorkspaceScopedOwner(input: {
  scope: WorkspaceScope;
  actorId: string;
  ownerUserId?: string | null;
}): string | null {
  const ownerUserId =
    input.ownerUserId !== undefined
      ? input.ownerUserId
      : ownerUserIdForWorkspaceScope(input.scope, input.actorId);

  assertWorkspaceScopeOwner(input.scope, ownerUserId);

  return ownerUserId;
}

// ============================================================================
// Who may use a team- or personal-scoped resource (#1224, #1153)
//
// The product rule: a caller that is not a person — a service account, an API
// gateway's consumer, ROBOTELOS's own service — uses only what is shared with the
// whole team. It never reaches a member's personal agent, personality, prompt or
// skill, whatever user id the turn happens to run as.
//
// That last clause is the reason this is a VIEWER and not a user id. Every
// machine turn runs as `SERVICE_USER_UUID`, and the publish / serving snapshot
// deliberately lets that id see personal content, so the snapshot of a personal
// agent is complete. A user id therefore cannot tell "the publish path" from "a
// service account calling in"; the viewer kind can, and it is decided from the
// server-set caller of the turn, never from anything a body names.
//
// A turn that names no caller at all (chat, workflows, automations) has NO
// viewer here: its callers keep their behaviour, which is not this predicate's
// to decide. Modelling it as a third kind that answers "yes" would put an
// allow-everything branch into the one function every check routes through.
// ============================================================================

/** Who is asking to use a scoped resource. */
export type ResourceViewer =
  /** A signed-in person: their own personal resources and the team's. */
  | { readonly kind: 'person'; readonly userId: string }
  /** Any caller that is not a person: the team's resources only. */
  | { readonly kind: 'team_only' };

/**
 * The one team-only viewer (#1224). Frozen and shared, so every check — the
 * repositories, the A2A router — asks about the same viewer rather than each
 * building its own literal.
 */
export const TEAM_ONLY_VIEWER: ResourceViewer = Object.freeze({
  kind: 'team_only',
} as const);

/** The one `TurnCaller` kind that is a person. */
export const PERSON_CALLER_KIND = 'user';

/**
 * Whether a caller of this kind may use only team-shared resources.
 *
 * Fails CLOSED (#1225): only `user` is a person, so every other kind -- a service
 * account, a gateway consumer, Robotelos's own service, and any kind added later -- is
 * team-only until someone decides here that it is a person, never the other way
 * round. A gateway counts as a machine until a gateway's end user is modelled as a
 * person of its own (#1176). No caller at all (null / undefined) is not a viewer
 * here: those turns keep their behaviour.
 */
export function isTeamOnlyCallerKind(kind: string | null | undefined): boolean {
  return kind != null && kind !== PERSON_CALLER_KIND;
}

/**
 * Whether a turn may use only team-shared resources (#1224, #1225, #1153) -- the
 * ONE rule every consumer asks: the config resolver (`extractDeploymentContext`),
 * the execution-context cache key, and the credential broker's callers. Asking
 * one function is what keeps the config a turn resolves, the cache line it lands
 * in and the credentials it may use from disagreeing.
 *
 * Two server-set facts can say so, and either is enough:
 * - `caller`, on a live turn: any kind but `user` (`isTeamOnlyCallerKind`);
 * - `downstreamPrincipal`, on a worker's plan step: the worker rebuilds the
 *   step's context from the plan's record, which keeps the plan's principal and NO
 *   caller (submit-plan-tool.ts). A service account's steps are team-only by it.
 *   A `user` or `service` principal says nothing: a workflow's service principal
 *   is not a caller, and gateway and service callers own no plans (#1151).
 *
 * Structural, so the domain package need not import agent-runtime's types.
 */
export function isTeamOnlyTurn(turn: {
  readonly caller?: { readonly kind: string } | null | undefined;
  readonly downstreamPrincipal?: { readonly kind: string } | null | undefined;
}): boolean {
  return (
    turn.downstreamPrincipal?.kind === 'service_account' ||
    isTeamOnlyCallerKind(turn.caller?.kind)
  );
}

/**
 * Whether `viewer` may use a resource of this scope and owner.
 *
 * Fails CLOSED on anything it cannot confirm — the #466 lesson. A scope that is
 * neither `team` nor `personal` never means "shared": `*_scope_valid` makes it
 * unstorable, so it means the read did not select the column (or RLS hid the
 * parent row), and exactly that kind of projection drift is what this guards. A
 * personal row with no owner is the same case one column over
 * (`*_scope_owner_check` makes it unstorable too).
 */
export function viewerMayUseResource(
  viewer: ResourceViewer,
  resource: {
    readonly scope?: string | null;
    readonly ownerUserId?: string | null;
  },
): boolean {
  if (resource.scope === WorkspaceScope.Team) {
    return true;
  }
  if (resource.scope !== WorkspaceScope.Personal) {
    return false;
  }
  if (viewer.kind === 'team_only') {
    return false;
  }
  return resource.ownerUserId != null && resource.ownerUserId === viewer.userId;
}
