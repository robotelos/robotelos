// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/** The google.rpc.Code names, by number, as the gateway renders `code` in an error body. */
const grpcCodeNames: Readonly<Record<number, string>> = {
  0: "OK",
  1: "CANCELLED",
  2: "UNKNOWN",
  3: "INVALID_ARGUMENT",
  4: "DEADLINE_EXCEEDED",
  5: "NOT_FOUND",
  6: "ALREADY_EXISTS",
  7: "PERMISSION_DENIED",
  8: "RESOURCE_EXHAUSTED",
  9: "FAILED_PRECONDITION",
  10: "ABORTED",
  11: "OUT_OF_RANGE",
  12: "UNIMPLEMENTED",
  13: "INTERNAL",
  14: "UNAVAILABLE",
  15: "DATA_LOSS",
  16: "UNAUTHENTICATED",
};

/** One entry of `google.rpc.Status.details`: a protobuf Any rendered as JSON, with its `@type`. */
export type ErrorDetail = { "@type"?: string } & Record<string, unknown>;

/** The `google.rpc.ErrorInfo` of an error, when the server attached one. */
export interface ErrorInfo {
  reason: string;
  domain?: string;
  metadata?: Record<string, string>;
}

/** The reason the server gives for a stale `expectedVersion` (HTTP 409, gRPC ABORTED). */
export const VERSION_CONFLICT = "VERSION_CONFLICT";

/**
 * A failed Control API call. `status` is the HTTP status, `grpcCode` the `google.rpc.Code` in the body.
 * The gateway maps FAILED_PRECONDITION (9) to HTTP 400, not 412, so test `grpcCode`, not only `status`.
 */
export class ControlApiError extends Error {
  readonly status: number;
  readonly grpcCode: number | undefined;
  readonly details: readonly ErrorDetail[];

  constructor(status: number, message: string, options: { grpcCode?: number; details?: readonly ErrorDetail[] } = {}) {
    super(message);
    this.name = "ControlApiError";
    this.status = status;
    this.grpcCode = options.grpcCode;
    this.details = options.details ?? [];
  }

  /** The gRPC code as a name such as `ABORTED`, or undefined when the body carried none. */
  get grpcCodeName(): string | undefined {
    return this.grpcCode === undefined ? undefined : grpcCodeNames[this.grpcCode];
  }

  /** The first `google.rpc.ErrorInfo` among the details. */
  get errorInfo(): ErrorInfo | undefined {
    for (const detail of this.details) {
      const type = detail["@type"];
      const reason = detail["reason"];
      if (typeof type === "string" && type.endsWith("google.rpc.ErrorInfo") && typeof reason === "string") {
        const info: ErrorInfo = { reason };
        const domain = detail["domain"];
        const metadata = detail["metadata"];
        if (typeof domain === "string") info.domain = domain;
        if (metadata !== null && typeof metadata === "object") info.metadata = metadata as Record<string, string>;
        return info;
      }
    }
    return undefined;
  }

  /** The ErrorInfo reason, such as `VERSION_CONFLICT`. */
  get reason(): string | undefined {
    return this.errorInfo?.reason;
  }

  /** True when a change named an `expectedVersion` that is no longer the current one. */
  get isVersionConflict(): boolean {
    return this.reason === VERSION_CONFLICT;
  }
}

/** Builds a ControlApiError from a response status and the parsed body (a `google.rpc.Status` when the gateway wrote it). */
export function errorFromBody(status: number, body: unknown, statusText = ""): ControlApiError {
  let message = statusText || "The Control API refused the request.";
  let grpcCode: number | undefined;
  let details: ErrorDetail[] = [];
  if (body !== null && typeof body === "object") {
    const record = body as { code?: unknown; message?: unknown; details?: unknown };
    if (typeof record.message === "string" && record.message !== "") message = record.message;
    if (typeof record.code === "number") grpcCode = record.code;
    if (Array.isArray(record.details)) details = record.details.filter((d): d is ErrorDetail => d !== null && typeof d === "object");
  }
  return new ControlApiError(status, message, { ...(grpcCode === undefined ? {} : { grpcCode }), details });
}

/** Reads a failed fetch Response (JSON or not) into a ControlApiError. */
export async function errorFromResponse(response: Response): Promise<ControlApiError> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    // The body was not JSON; the status text stands.
  }
  return errorFromBody(response.status, body, response.statusText);
}
