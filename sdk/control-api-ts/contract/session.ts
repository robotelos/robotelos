// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/**
 * Signs in to the Control API's web server the way a browser does, with a node fetch and a small cookie jar:
 * GET /auth/login, the Keycloak login form, then the callback, which sets `robotelos_session`.
 * It returns the headers a caller of the REST gateway sends: the session cookie, and the Origin that writes need.
 */

type Jar = Map<string, Map<string, string>>;

function storeCookies(jar: Jar, url: URL, response: Response): void {
  const cookies = jar.get(url.host) ?? new Map<string, string>();
  for (const line of response.headers.getSetCookie()) {
    const pair = line.split(";", 1)[0] ?? "";
    const eq = pair.indexOf("=");
    if (eq < 1) continue;
    const name = pair.slice(0, eq).trim();
    const value = pair.slice(eq + 1).trim();
    const deleted = value === "" || /;\s*max-age=0/i.test(line) || /;\s*max-age=-/i.test(line);
    if (deleted) cookies.delete(name);
    else cookies.set(name, value);
  }
  jar.set(url.host, cookies);
}

function cookieHeader(jar: Jar, url: URL): string {
  return [...(jar.get(url.host) ?? [])].map(([name, value]) => `${name}=${value}`).join("; ");
}

async function step(jar: Jar, url: URL, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers);
  const cookie = cookieHeader(jar, url);
  if (cookie !== "") headers.set("cookie", cookie);
  const response = await fetch(url, { ...init, headers, redirect: "manual" });
  storeCookies(jar, url, response);
  return response;
}

function location(response: Response, from: URL): URL {
  const next = response.headers.get("location");
  if (!next) throw new Error(`${from.origin}${from.pathname} answered ${response.status} without a Location header`);
  return new URL(next, from);
}

export interface Session {
  /** Headers for createClient: the session cookie and the Origin of the web server. */
  headers: Record<string, string>;
  /** The account the user starts in. */
  activeAccountId: string;
}

/** Signs in as `email` and returns the headers of the session. The password is never logged. */
export async function signIn(baseUrl: string, email: string, password: string): Promise<Session> {
  const base = new URL(baseUrl);
  const jar: Jar = new Map();

  let url = new URL("/auth/login", base);
  const login = await step(jar, url);
  if (login.status < 300 || login.status > 399) throw new Error(`GET /auth/login answered ${login.status}`);
  url = location(login, url);

  const page = await step(jar, url);
  if (page.status !== 200) throw new Error(`the identity provider's login page answered ${page.status}`);
  const html = await page.text();
  const formTag = /<form\b[^>]*\bid="kc-form-login"[^>]*>/.exec(html)?.[0];
  const action = formTag && /\baction="([^"]+)"/.exec(formTag)?.[1];
  if (!action) throw new Error("the login page has no kc-form-login form");
  const formUrl = new URL(action.replaceAll("&amp;", "&"), url);

  const submitted = await step(jar, formUrl, {
    method: "POST",
    headers: { "content-type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ username: email, password, credentialId: "" }).toString(),
  });
  if (submitted.status < 300 || submitted.status > 399) throw new Error(`the login form answered ${submitted.status}: sign-in refused`);
  const callback = location(submitted, formUrl);
  if (callback.origin !== base.origin || callback.pathname !== "/auth/callback") {
    throw new Error(`the login returned to ${callback.origin}${callback.pathname}, not to ${base.origin}/auth/callback`);
  }

  const done = await step(jar, callback);
  if (done.status < 300 || done.status > 399) throw new Error(`GET /auth/callback answered ${done.status}`);
  const session = jar.get(base.host)?.get("robotelos_session");
  if (!session) throw new Error("the callback set no robotelos_session cookie");

  const headers = { cookie: `robotelos_session=${session}`, origin: base.origin };
  const me = await fetch(new URL("/api/v1/users/me", base), { headers });
  if (!me.ok) throw new Error(`GET /api/v1/users/me answered ${me.status}`);
  const { activeAccountId } = (await me.json()) as { activeAccountId?: string };
  if (!activeAccountId) throw new Error("the signed-in user has no active account");
  return { headers, activeAccountId };
}
