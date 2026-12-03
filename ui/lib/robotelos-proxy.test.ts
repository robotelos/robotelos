// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { proxyRobotelosRequest } from "./robotelos-proxy";

describe("proxyRobotelosRequest", () => {
  const fetchMock = vi.fn(async () => new Response("ok"));

  beforeEach(() => {
    fetchMock.mockClear();
    vi.stubGlobal("fetch", fetchMock);
    vi.stubEnv("ROBOTELOS_WEB_API_URL", "http://api.internal:8090");
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
  });

  const upstreamOf = () => {
    const [url] = fetchMock.mock.calls[0] as unknown as [URL];
    return url;
  };

  it("forwards the path and the query to the configured upstream", async () => {
    await proxyRobotelosRequest(new Request("http://ui.example/api/v1/accounts?pageSize=5"));
    expect(upstreamOf().origin).toBe("http://api.internal:8090");
    expect(upstreamOf().pathname).toBe("/api/v1/accounts");
    expect(upstreamOf().search).toBe("?pageSize=5");
  });

  it.each(["//evil.example/x", "///evil.example/x", "/\evil.example/x"])(
    "never leaves the configured upstream for a path that looks like another host: %s",
    async (path) => {
      await proxyRobotelosRequest(new Request(`http://ui.example${path}`));
      expect(fetchMock).toHaveBeenCalledTimes(1);
      expect(upstreamOf().origin).toBe("http://api.internal:8090");
    },
  );
});
