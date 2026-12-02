// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { ControlApiError, createClient, errorFromBody, errorFromResponse, lockBody, lockQuery, paginate, paginateItems, unwrap, versionLock } from "../src/index.js";

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

/** The body the gateway writes for a stale expectedVersion (HTTP 409, gRPC ABORTED, ErrorInfo VERSION_CONFLICT). */
const versionConflict = {
  code: 10,
  message: "model m1 is at version 4, not 3",
  details: [{ "@type": "type.googleapis.com/google.rpc.ErrorInfo", reason: "VERSION_CONFLICT", domain: "robotelos.controlplane.v1", metadata: { currentVersion: "4" } }],
};

describe("createClient", () => {
  it("sends the base URL, the headers and the body to the injected fetch", async () => {
    const seen: Request[] = [];
    const client = createClient({
      baseUrl: "https://robotelos.test/",
      headers: { cookie: "robotelos_session=abc", origin: "https://robotelos.test" },
      fetch: async (request) => {
        seen.push(request);
        return json(200, { id: "m1", version: 1 });
      },
    });
    const { data } = await client.GET("/api/v1/accounts/{accountId}/models/{modelId}", {
      params: { path: { accountId: "acme", modelId: "m1" } },
    });
    expect(data).toEqual({ id: "m1", version: 1 });
    const request = seen[0]!;
    expect(request.url).toBe("https://robotelos.test/api/v1/accounts/acme/models/m1");
    expect(request.method).toBe("GET");
    expect(request.headers.get("cookie")).toBe("robotelos_session=abc");
    expect(request.headers.get("origin")).toBe("https://robotelos.test");
  });

  it("refuses an empty baseUrl", () => {
    expect(() => createClient({ baseUrl: "" })).toThrow(TypeError);
  });

  it("sends the lock of a PUT in the body and the lock of an archive in the query", async () => {
    const seen: { url: string; method: string; body: string }[] = [];
    const client = createClient({
      baseUrl: "https://robotelos.test",
      fetch: async (request) => {
        seen.push({ url: request.url, method: request.method, body: await request.text() });
        return json(200, {});
      },
    });
    const path = { accountId: "acme", modelId: "m1" };
    await client.PUT("/api/v1/accounts/{accountId}/models/{modelId}", {
      params: { path },
      body: { spec: { name: "gpt" }, ...lockBody(versionLock({ expectedVersion: 3 })) },
    });
    await client.POST("/api/v1/accounts/{accountId}/models/{modelId}:archive", {
      params: { path, query: lockQuery(versionLock({ force: true })) },
    });
    expect(JSON.parse(seen[0]!.body)).toEqual({ spec: { name: "gpt" }, expectedVersion: 3 });
    expect(seen[1]!.url).toBe("https://robotelos.test/api/v1/accounts/acme/models/m1:archive?force=true");
  });

  it("unwrap returns the data and throws a ControlApiError for an error body", async () => {
    const answers = [json(200, { id: "m1" }), json(409, versionConflict)];
    const client = createClient({ baseUrl: "https://robotelos.test", fetch: async () => answers.shift()! });
    const path = { accountId: "acme", modelId: "m1" };
    const ok = unwrap(await client.GET("/api/v1/accounts/{accountId}/models/{modelId}", { params: { path } }));
    expect(ok).toEqual({ id: "m1" });
    const result = await client.GET("/api/v1/accounts/{accountId}/models/{modelId}", { params: { path } });
    let failure: unknown;
    try {
      unwrap(result);
    } catch (e) {
      failure = e;
    }
    expect(failure).toBeInstanceOf(ControlApiError);
    expect((failure as ControlApiError).isVersionConflict).toBe(true);
  });
});

describe("paginate", () => {
  const pages = [
    { models: ["a", "b"], nextPageToken: "t1" },
    { models: ["c", "d"], nextPageToken: "t2" },
    { models: ["e"], nextPageToken: "" },
  ];
  const fake = () => {
    const requests: { pageToken?: string; pageSize?: number }[] = [];
    const fetchPage = async (request: { pageToken?: string; pageSize?: number }) => {
      requests.push({ ...request });
      const index = request.pageToken === undefined ? 0 : request.pageToken === "t1" ? 1 : 2;
      return pages[index]!;
    };
    return { requests, fetchPage };
  };

  it("walks three pages, passing the token and the page size", async () => {
    const { requests, fetchPage } = fake();
    const rows: string[] = [];
    for await (const row of paginateItems(fetchPage, (page) => page.models, { pageSize: 2 })) rows.push(row);
    expect(rows).toEqual(["a", "b", "c", "d", "e"]);
    expect(requests).toEqual([{ pageSize: 2 }, { pageToken: "t1", pageSize: 2 }, { pageToken: "t2", pageSize: 2 }]);
  });

  it("yields whole pages", async () => {
    const { fetchPage } = fake();
    const seen: number[] = [];
    for await (const page of paginate(fetchPage)) seen.push(page.models.length);
    expect(seen).toEqual([2, 2, 1]);
  });

  it("starts from a given token", async () => {
    const { requests, fetchPage } = fake();
    for await (const page of paginate(fetchPage, { pageToken: "t2" })) void page;
    expect(requests).toEqual([{ pageToken: "t2" }]);
  });

  it("stops when the signal aborts between pages and hands the signal to each request", async () => {
    const controller = new AbortController();
    const signals: (AbortSignal | undefined)[] = [];
    const rows: string[] = [];
    const fetchPage = async (request: { pageToken?: string; signal?: AbortSignal }) => {
      signals.push(request.signal);
      return pages[request.pageToken === undefined ? 0 : 1]!;
    };
    for await (const row of paginateItems(fetchPage, (page) => page.models, { signal: controller.signal })) {
      rows.push(row);
      if (row === "c") controller.abort();
    }
    expect(rows).toEqual(["a", "b", "c"]);
    expect(signals).toEqual([controller.signal, controller.signal]);
  });

  it("does not request anything when the signal is already aborted", async () => {
    const { requests, fetchPage } = fake();
    const controller = new AbortController();
    controller.abort();
    for await (const page of paginate(fetchPage, { signal: controller.signal })) void page;
    expect(requests).toEqual([]);
  });

  it("throws on a repeated token instead of looping", async () => {
    const fetchPage = async () => ({ nextPageToken: "same" });
    const run = async () => {
      for await (const page of paginate(fetchPage)) void page;
    };
    await expect(run()).rejects.toThrow(/twice/);
  });

  it("works against the client's list operation", async () => {
    const urls: string[] = [];
    const client = createClient({
      baseUrl: "https://robotelos.test",
      fetch: async (request) => {
        urls.push(request.url);
        const token = new URL(request.url).searchParams.get("pageToken");
        return json(200, token ? { models: [{ id: "m2" }] } : { models: [{ id: "m1" }], nextPageToken: "t1" });
      },
    });
    const ids: (string | undefined)[] = [];
    const list = async ({ pageToken, pageSize }: { pageToken?: string; pageSize?: number }) =>
      unwrap(await client.GET("/api/v1/accounts/{accountId}/models", { params: { path: { accountId: "acme" }, query: { pageToken, pageSize } } }));
    for await (const model of paginateItems(list, (page) => page.models, { pageSize: 1 })) ids.push(model.id);
    expect(ids).toEqual(["m1", "m2"]);
    expect(urls[1]).toContain("pageToken=t1");
    expect(urls[0]).toContain("pageSize=1");
  });
});

describe("versionLock", () => {
  it("accepts an expected version", () => {
    expect(versionLock({ expectedVersion: 3 })).toEqual({ expectedVersion: 3 });
    expect(lockBody(versionLock({ expectedVersion: 3 }))).toEqual({ expectedVersion: 3 });
    expect(lockQuery(versionLock({ expectedVersion: 3 }))).toEqual({ expectedVersion: 3 });
  });
  it("accepts force, also with expectedVersion left undefined or force false", () => {
    expect(versionLock({ force: true })).toEqual({ force: true });
    expect(versionLock({ force: true, expectedVersion: undefined })).toEqual({ force: true });
    expect(lockBody(versionLock({ force: true }))).toEqual({ force: true });
    expect(versionLock({ force: false, expectedVersion: 1 })).toEqual({ expectedVersion: 1 });
  });
  it("refuses both, as a client-side choice (the server would accept both)", () => {
    expect(() => versionLock({ expectedVersion: 2, force: true })).toThrow(/not both/);
  });
  it("refuses neither, and force: false alone", () => {
    expect(() => versionLock({})).toThrow(/expectedVersion or force/);
    expect(() => versionLock({ force: false })).toThrow(TypeError);
  });
  it("refuses a version below 1 or a fraction (the server's rule is >= 1)", () => {
    expect(() => versionLock({ expectedVersion: 0 })).toThrow(RangeError);
    expect(() => versionLock({ expectedVersion: -1 })).toThrow(RangeError);
    expect(() => versionLock({ expectedVersion: 1.5 })).toThrow(RangeError);
  });
});

describe("ControlApiError", () => {
  it("maps a version conflict body: status, code, message and ErrorInfo", () => {
    const error = errorFromBody(409, versionConflict, "Conflict");
    expect(error).toBeInstanceOf(Error);
    expect(error.name).toBe("ControlApiError");
    expect(error.status).toBe(409);
    expect(error.grpcCode).toBe(10);
    expect(error.grpcCodeName).toBe("ABORTED");
    expect(error.message).toBe("model m1 is at version 4, not 3");
    expect(error.reason).toBe("VERSION_CONFLICT");
    expect(error.errorInfo).toEqual({ reason: "VERSION_CONFLICT", domain: "robotelos.controlplane.v1", metadata: { currentVersion: "4" } });
    expect(error.isVersionConflict).toBe(true);
    expect(error.details).toHaveLength(1);
  });

  it("reads a failed Response: a JSON body, and a body that is not JSON", async () => {
    const json = await errorFromResponse(new Response(JSON.stringify(versionConflict), { status: 409, statusText: "Conflict" }));
    expect(json.isVersionConflict).toBe(true);
    expect(json.status).toBe(409);
    const text = await errorFromResponse(new Response("upstream down", { status: 502, statusText: "Bad Gateway" }));
    expect(text).toBeInstanceOf(ControlApiError);
    expect(text.status).toBe(502);
    expect(text.isVersionConflict).toBe(false);
  });

  it("keeps FAILED_PRECONDITION as gRPC code 9 on HTTP 400", () => {
    const error = errorFromBody(400, { code: 9, message: "model is archived", details: [] });
    expect(error.status).toBe(400);
    expect(error.grpcCodeName).toBe("FAILED_PRECONDITION");
    expect(error.isVersionConflict).toBe(false);
    expect(error.errorInfo).toBeUndefined();
  });

  it("falls back to the status text when the body is not a Status", () => {
    const error = errorFromBody(502, "<html>bad gateway</html>", "Bad Gateway");
    expect(error.message).toBe("Bad Gateway");
    expect(error.grpcCode).toBeUndefined();
    expect(error.grpcCodeName).toBeUndefined();
    expect(error.details).toEqual([]);
    expect(errorFromBody(500, undefined).message).toMatch(/refused/);
  });

  it("ignores non-object details and a detail that is not ErrorInfo", () => {
    const error = errorFromBody(400, { code: 3, message: "bad", details: ["x", null, { "@type": "type.googleapis.com/google.rpc.BadRequest", fieldViolations: [] }] });
    expect(error.details).toHaveLength(1);
    expect(error.errorInfo).toBeUndefined();
  });
});
