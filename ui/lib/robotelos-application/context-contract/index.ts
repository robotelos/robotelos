// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// normalizeContextPath and prepareTemplateRenderContext of @robotelos/application
// context-contract (service.ts).
const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null && !Array.isArray(value);

export function normalizeContextPath(path: string): string {
  if (path.startsWith("requestContext.")) {
    return `request.${path.slice("requestContext.".length)}`;
  }

  return path;
}

export function prepareTemplateRenderContext(vars: Record<string, unknown>) {
  const request = isRecord(vars.request) ? vars.request : isRecord(vars.requestContext) ? vars.requestContext : undefined;
  const runtime = isRecord(vars.runtime) ? vars.runtime : undefined;

  return {
    ...vars,
    ...(request ? { request, requestContext: request } : {}),
    ...(runtime ? { runtime } : {}),
  };
}
