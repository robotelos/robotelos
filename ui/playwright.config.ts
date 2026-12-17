import { defineConfig, devices } from "@playwright/test";
import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const laneFile = path.join(repoRoot, ".env.dev-ports.local");
const laneSettings = new Map<string, string>();
if (existsSync(laneFile)) {
  for (const line of readFileSync(laneFile, "utf8").split(/\r?\n/)) {
    const match = /^([A-Z0-9_]+)=(.*)$/.exec(line);
    if (match) laneSettings.set(match[1], match[2]);
  }
}
const offset = Number(laneSettings.get("ROBOTELOS_DEV_PORT_OFFSET") ?? 0);
const uiPort = process.env.ROBOTELOS_UI_PORT ?? laneSettings.get("ROBOTELOS_UI_PORT") ?? String(3000 + offset);
const baseURL = process.env.PLAYWRIGHT_BASE_URL ?? `http://127.0.0.1:${uiPort}`;
// Set by scripts/ui-e2e.ps1 when the real stack (PostgreSQL, Keycloak, the Go control plane) is up. The
// project `live` below signs in as a real user and only exists then; nothing here is mocked, and there is no project
// that runs without the stack (the browser tests of the old `chromium` project answered the API in the browser).
const live = Boolean(process.env.PLAYWRIGHT_LIVE_BASE_URL);
// The stand-in Control API of the `stub` project (e2e/support/control-api-server.mjs): the pages that load their list on the
// server call it, and page.route cannot reach a call the Next.js server makes. It answers only requests that carry its cookie.
const stubApiPort = process.env.ROBOTELOS_E2E_STUB_PORT ?? "8293";
const signedIn = { storageState: ".auth/workspace-owner.json" };

// One folder per page or feature under e2e/. A spec is named by how it runs, and a project selects its specs by that name, not by
// the folder:
//   *.stub.spec.ts     no stack: stubs in the browser or the stand-in Control API      -> project `stub`
//   *.gateway.spec.ts  the gateway of scripts/ui-e2e.ps1 (skips without it)            -> project `gateway`
//   *.live.spec.ts     the whole stack, signed in as a real user                      -> project `live`
//   *.install.spec.ts  the Kubernetes installation                                    -> project `install`
// The CRUD tests are live specs like the others (e2e/<feature>/*-crud.live.spec.ts and beside).
export default defineConfig({
  testDir: "./e2e",
  fullyParallel: true,
  forbidOnly: Boolean(process.env.CI),
  retries: process.env.CI ? 2 : 0,
  reporter: process.env.CI ? "github" : "list",
  globalSetup: "./e2e/support/global-setup.ts",
  // Elements are named by data-test. The few elements of this application that carry data-testid (the
  // playground, the MCP delete dialog) are found by specs that say so with test.use({ testIdAttribute: "data-testid" }).
  use: { baseURL, trace: "retain-on-failure", testIdAttribute: "data-test", ...devices["Desktop Chrome"] },
  projects: [
    // The pages against stand-ins, without a stack: the Deployments screens (a stand-in Platform API in the browser,
    // e2e/deployments/support/stub.ts; the rollout API is not in the control plane of this branch yet, and once it is, a live
    // spec replaces them), the account pages (a stand-in Accounts service, e2e/accounts/support/stub.ts; the Go side of these
    // operations exists, the stub keeps the tests free of a stack), and the shared components (wizard, list filters, top bar) and
    // the sign-in return path, on client pages and on pages that call the stand-in Control API (e2e/support/stub.ts).
    { name: "stub", testMatch: "**/*.stub.spec.ts", use: { ...devices["Desktop Chrome"] } },
    // The agent playground: the page, the proxy and the real gateway with its mock agent (started by scripts/ui-e2e.ps1; the
    // tests skip without it), against a stand-in Control API.
    { name: "gateway", testMatch: "**/*.gateway.spec.ts", use: { ...devices["Desktop Chrome"] } },
    ...(live
      ? [
          // The tests that sign in through the real login and use the real API. Its storageState is the one way a spec is
          // signed in (e2e/support/global-setup.ts writes it).
          { name: "live", testMatch: "**/*.live.spec.ts", use: { ...devices["Desktop Chrome"], ...signedIn } },
        ]
      : []),
    // Against the installation of scripts/k8s-install.sh (make test-k8s-install): the real UI, Keycloak and control plane.
    ...(process.env.ROBOTELOS_INSTALL_UI
      ? [
          {
            name: "install",
            testMatch: "**/*.install.spec.ts",
            workers: 1,
            use: {
              ...devices["Desktop Chrome"],
              baseURL: process.env.ROBOTELOS_INSTALL_UI,
              // A browser that is already installed, when it is not the build this Playwright version asks for.
              ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE ? { launchOptions: { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE } } : {}),
            },
          },
        ]
      : []),
  ],
  webServer: process.env.PLAYWRIGHT_BASE_URL || process.env.ROBOTELOS_INSTALL_UI
    ? undefined
    : [
        {
          command: "node e2e/support/control-api-server.mjs",
          port: Number(stubApiPort),
          reuseExistingServer: !process.env.CI,
          timeout: 30_000,
          env: { ROBOTELOS_E2E_STUB_PORT: stubApiPort },
        },
        {
          command: "node scripts/next.mjs dev",
          url: baseURL,
          reuseExistingServer: !process.env.CI,
          timeout: 120_000,
          // The UI proxies /robocop to the gateway that scripts/ui-e2e.ps1 starts (e2e/playground/support/protocol-server.ts).
          // The server-side calls of the pages go to the stand-in Control API (it refuses requests without its cookie, which
          // is what the other projects meet without a stack).
          env: {
            ROBOTELOS_PROTOCOL_URL: `http://127.0.0.1:${process.env.ROBOTELOS_E2E_PROTOCOL_PORT ?? 8791}`,
            // The gateway the conversation token is for (e2e/playground/support/protocol-server.ts has the same defaults).
            ROBOTELOS_PROTOCOL_ENVIRONMENT: process.env.ROBOTELOS_E2E_PROTOCOL_ENVIRONMENT ?? "dev",
            ROBOTELOS_PROTOCOL_FLEET_ID: process.env.ROBOTELOS_E2E_PROTOCOL_FLEET_ID ?? "00000000-0000-4000-8000-00000000e2e0",
            ROBOTELOS_WEB_API_URL: process.env.ROBOTELOS_WEB_API_URL ?? `http://127.0.0.1:${stubApiPort}`,
            NEXT_PUBLIC_ENABLE_PERSONAL_ACCOUNT_DELETION: "true",
            // The version the page shows (lib/version.ts); e2e/shell/version.stub.spec.ts expects exactly this value.
            NEXT_PUBLIC_ROBOTELOS_VERSION: "0.0.0-e2e.660",
            NEXT_PUBLIC_OIDC_ISSUER: process.env.NEXT_PUBLIC_OIDC_ISSUER ?? "http://127.0.0.1:8082/realms/robotelos",
          },
        },
      ],
});
