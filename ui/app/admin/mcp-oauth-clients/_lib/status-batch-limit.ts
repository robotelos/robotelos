/**
 * Upper bound on how many clients one review action may re-status.
 *
 * Shared so the server action's validation and the UI guard agree: registration
 * (RFC 7591 DCR) is unauthenticated, so the table can in principle be flooded,
 * and "select all" must not silently build a request the server will reject.
 */
export const MAX_CLIENT_STATUS_BATCH = 500;
