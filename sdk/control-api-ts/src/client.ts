// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import createOpenApiClient from "openapi-fetch";
import { errorFromBody } from "./errors.js";
import type { paths } from "./generated/schema.js";

export interface ClientOptions {
  /** The origin of the REST gateway, for example `https://robotelos.example`. */
  baseUrl: string;
  /**
   * The fetch to use. Wrap it to add authentication that changes per request (a cookie, a token).
   * Defaults to `globalThis.fetch`.
   */
  fetch?: (request: Request) => Promise<Response>;
  /** Headers sent with every request. Authentication is the caller's: nothing is read from the environment. */
  headers?: Record<string, string>;
}

export type ControlApiClient = ReturnType<typeof createClient>;

/** A typed client of the Control API's REST gateway, from the generated `paths`. */
export function createClient(options: ClientOptions) {
  if (!options.baseUrl) throw new TypeError("createClient needs a baseUrl.");
  return createOpenApiClient<paths>({
    baseUrl: options.baseUrl,
    ...(options.fetch ? { fetch: options.fetch } : {}),
    ...(options.headers ? { headers: options.headers } : {}),
  });
}

/**
 * Returns `data` of an openapi-fetch result or throws a ControlApiError built from its error body.
 * A network failure is not a result: fetch rejects, and that rejection is not wrapped.
 */
export function unwrap<Data, Err>(result: { data?: Data; error?: Err; response: Response }): Data {
  if (result.error !== undefined || !result.response.ok) {
    throw errorFromBody(result.response.status, result.error, result.response.statusText);
  }
  return result.data as Data;
}
