// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Starts what a moderated usability session needs: the stand-in API and the UI pointed at it.
// Usage: node scripts/usability.mjs   (then open the facilitator page it prints)

import { spawn } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { createMock } from "../usability/mock-api.mjs";

const uiRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const uiPort = process.env.ROBOTELOS_UI_PORT ?? "3000";
const mock = createMock({ port: Number(process.env.ROBOTELOS_USABILITY_PORT ?? 8099), ui: `http://127.0.0.1:${uiPort}` });
const apiPort = await mock.listen();

console.log(`\nFacilitator page (keep this to yourself): http://127.0.0.1:${apiPort}/__facilitator`);
console.log(`Participant starts at:                   http://127.0.0.1:${uiPort}/workspace/22222222-2222-4222-8222-222222222222/deployments\n`);

const ui = spawn(process.execPath, [path.join(uiRoot, "scripts", "next.mjs"), "dev"], {
  cwd: uiRoot, stdio: "inherit",
  env: { ...process.env, ROBOTELOS_UI_PORT: uiPort, ROBOTELOS_WEB_HTTP_PORT: String(apiPort), ROBOTELOS_WEB_API_URL: `http://127.0.0.1:${apiPort}` },
});
const stop = () => { ui.kill(); void mock.close().then(() => process.exit(0)); };
process.on("SIGINT", stop);
process.on("SIGTERM", stop);
ui.on("exit", (code) => process.exit(code ?? 0));
