// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Regenerates src/generated/schema.ts into a temporary file and fails when it differs from the committed one.
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const spec = join(root, "..", "..", "api", "openapi", "controlplane.v1.json");
const committed = join(root, "src", "generated", "schema.ts");
const tmp = mkdtempSync(join(tmpdir(), "control-api-"));
try {
  const out = join(tmp, "schema.ts");
  const bin = join(root, "node_modules", "openapi-typescript", "bin", "cli.js");
  execFileSync(process.execPath, [bin, spec, "-o", out], { stdio: "ignore" });
  if (readFileSync(out, "utf8") !== readFileSync(committed, "utf8")) {
    console.error("src/generated/schema.ts is stale: run `pnpm generate` and commit the result.");
    process.exit(1);
  }
  console.log("src/generated/schema.ts is up to date.");
} finally {
  rmSync(tmp, { recursive: true, force: true });
}
