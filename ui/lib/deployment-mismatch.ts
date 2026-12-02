/**
 * Recognising "this tab is running a different build than the server".
 *
 * WHY THIS IS NEEDED. Two things in a Next.js app are bound to the build they
 * came from, and a redeploy breaks both for an already-loaded tab:
 *
 *   - A Server Action's id is derived from the build. A tab holding build A
 *     calls an id build B does not know, and the server answers
 *     `Failed to find Server Action "…"`. Retrying cannot help: the call has no
 *     stable address.
 *   - A lazily loaded chunk carries a content hash in its file name. Once the
 *     old tasks are gone nobody serves `chunk-a1b2c3.js`, and any navigation
 *     that fetches it first fails.
 *
 * Measured on staging 2026-09-15 09:03, during a rollout with four web tasks
 * across two task-definition revisions: the Server Action failures appeared
 * intermittently, which is worse than failing outright — it looks like a random
 * fault. It cost three misread measurements while debugging something else.
 *
 * WHAT THIS IS NOT. It does not prevent the break; that is not possible for a
 * tab that has already loaded. A deploy may REQUIRE a reload. It must not
 * silently half-work, and turning that silence into one nameable state is the
 * whole purpose.
 */

/**
 * Next.js's message when a Server Action id is unknown to the server.
 *
 * Matched on the STABLE half of the sentence. The id and the advisory tail
 * ("This request might be from an older or newer deployment") have both changed
 * between Next versions; "Failed to find Server Action" has not.
 */
const SERVER_ACTION_MISS = 'failed to find server action';

/** Next.js/webpack's error when a hashed chunk no longer resolves. */
const CHUNK_LOAD_NAMES = ['chunkloaderror'];
const CHUNK_LOAD_MESSAGES = [
  'loading chunk',
  'failed to fetch dynamically imported module',
];

function messageOf(error: unknown): string {
  if (typeof error === 'string') {
    return error;
  }
  if (error instanceof Error) {
    return error.message;
  }
  if (
    typeof error === 'object' &&
    error !== null &&
    'message' in error &&
    typeof (error as { message: unknown }).message === 'string'
  ) {
    return (error as { message: string }).message;
  }
  return '';
}

function nameOf(error: unknown): string {
  if (error instanceof Error) {
    return error.name;
  }
  if (
    typeof error === 'object' &&
    error !== null &&
    'name' in error &&
    typeof (error as { name: unknown }).name === 'string'
  ) {
    return (error as { name: string }).name;
  }
  return '';
}

/**
 * Is this failure the one a redeploy causes?
 *
 * Deliberately NARROW. A false positive tells a user to reload when reloading
 * will not help, which trains them to ignore the notice — so an ordinary
 * network error, a 500 or an application error must not match. Only the two
 * failures that are genuinely build-identity-bound do.
 */
export function isDeploymentMismatchError(error: unknown): boolean {
  const message = messageOf(error).toLowerCase();
  const name = nameOf(error).toLowerCase();

  if (CHUNK_LOAD_NAMES.includes(name)) {
    return true;
  }
  if (message.includes(SERVER_ACTION_MISS)) {
    return true;
  }
  return CHUNK_LOAD_MESSAGES.some((needle) => message.includes(needle));
}

/**
 * The event a CAUGHT failure re-announces itself on.
 *
 * `DeploymentMismatchNotice` listens on `window` for `error` and
 * `unhandledrejection`, which is everything the browser reports BY ITSELF. A
 * Server Action called from a form is not in that set: the caller awaits it
 * inside a `try`, so the rejection is handled, and a handled rejection fires no
 * global event. The notice could not see the exact failure it exists for (#834).
 *
 * Namespaced rather than a bare word, because it travels on the same bus as
 * every DOM event.
 */
export const DEPLOYMENT_MISMATCH_EVENT = 'robotelos:deployment-mismatch';

/**
 * Announce a failure that was already caught, and say whether the notice takes
 * over from here.
 *
 * `true` means: this was a build-identity mismatch, it has been announced, and
 * the caller should show NOTHING of its own. Two messages for one event is
 * noise, and the one the caller would show is the worse of the two — Next.js's
 * sentence names an id and a "deployment", neither of which a user can act on,
 * while the notice offers the reload that actually fixes it.
 *
 * `false` for an ordinary failure — the caller's own error message is right and
 * must still appear. Also `false` when there is no event target at all (server
 * rendering): nothing could receive the announcement, so claiming the notice
 * will handle it would silence the error completely.
 */
export function reportDeploymentMismatch(
  error: unknown,
  target: EventTarget | undefined = globalThis.window,
): boolean {
  if (!isDeploymentMismatchError(error)) {
    return false;
  }
  if (!target) {
    return false;
  }

  target.dispatchEvent(new Event(DEPLOYMENT_MISMATCH_EVENT));
  return true;
}

/**
 * Every way this state can arrive, in one place.
 *
 * Extracted from the notice's `useEffect` so the path can be TESTED: this app's
 * vitest environment is `node` and its component tests are
 * `renderToStaticMarkup`, which never runs an effect. A subscription behind a
 * plain `EventTarget` is assertable; three `addEventListener` calls inside a
 * component are not, and the defect being fixed here was precisely a listener
 * set that did not cover the real case.
 *
 * Returns the unsubscribe.
 */
export function subscribeToDeploymentMismatch(
  onMismatch: () => void,
  target: EventTarget,
): () => void {
  const onError = (event: Event) => {
    const { error, message } = event as Event & {
      error?: unknown;
      message?: unknown;
    };
    if (isDeploymentMismatchError(error ?? message)) {
      onMismatch();
    }
  };

  const onRejection = (event: Event) => {
    const { reason } = event as Event & { reason?: unknown };
    if (isDeploymentMismatchError(reason)) {
      onMismatch();
    }
  };

  // Already classified by whoever caught it, so there is nothing to inspect.
  const onReported = () => onMismatch();

  target.addEventListener('error', onError);
  target.addEventListener('unhandledrejection', onRejection);
  target.addEventListener(DEPLOYMENT_MISMATCH_EVENT, onReported);

  return () => {
    target.removeEventListener('error', onError);
    target.removeEventListener('unhandledrejection', onRejection);
    target.removeEventListener(DEPLOYMENT_MISMATCH_EVENT, onReported);
  };
}
