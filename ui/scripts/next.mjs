// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { spawnSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const uiRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repoRoot = path.resolve(uiRoot, "..");
const laneFile = path.join(repoRoot, ".env.dev-ports.local");
const settings = new Map();
if (existsSync(laneFile)) {
  for (const line of readFileSync(laneFile, "utf8").split(/\r?\n/)) {
    const match = /^([A-Z0-9_]+)=(.*)$/.exec(line);
    if (match) settings.set(match[1], match[2]);
  }
}

const offset = Number(settings.get("ROBOTELOS_DEV_PORT_OFFSET") ?? 0);
const port = process.env.PORT ?? process.env.ROBOTELOS_UI_PORT ?? settings.get("ROBOTELOS_UI_PORT") ?? String(3000 + offset);
const apiPort = process.env.ROBOTELOS_WEB_HTTP_PORT ?? settings.get("ROBOTELOS_WEB_HTTP_PORT") ?? String(8090 + offset);
process.env.ROBOTELOS_WEB_API_URL ??= `http://127.0.0.1:${apiPort}`;
process.env.ROBOTELOS_WEB_ORIGIN ??= `http://127.0.0.1:${port}`;

const command = process.argv[2] ?? "dev";
if (command !== "dev" && command !== "start") {
  console.error("usage: node scripts/next.mjs [dev|start]");
  process.exit(2);
}
const next = path.join(uiRoot, "node_modules", "next", "dist", "bin", "next");
const result = spawnSync(process.execPath, [next, command, "--hostname", "127.0.0.1", "--port", String(port)], {
  cwd: uiRoot,
  stdio: "inherit",
  env: process.env,
});
if (result.error) throw result.error;
process.exitCode = result.status ?? 1;
