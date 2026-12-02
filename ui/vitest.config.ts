// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { fileURLToPath } from "node:url";

import { defineConfig } from "vitest/config";

const here = (path: string) => fileURLToPath(new URL(path, import.meta.url));

// Unit tests of pure logic: the helpers under app/**/_lib and lib, and the Robotelos components under
// components (rendered to markup: there is no browser here). The aliases are those of tsconfig.json for
// the packages that are plain folders.
export default defineConfig({
  resolve: {
    alias: [
      // `~/workspace/...` is the route tree under app/, the rest of `~/` is the root of the application.
      { find: /^~\/workspace\//, replacement: here("./app/workspace/") },
      { find: /^~\//, replacement: here("./") },
      { find: "@robotelos/application/agent-release-comparison", replacement: here("./lib/robotelos-application/agent-release-comparison/index.ts") },
      { find: "@robotelos/application/context-contract", replacement: here("./lib/robotelos-application/context-contract/index.ts") },
      { find: "@robotelos/application/prompt", replacement: here("./lib/robotelos-application/prompt/index.ts") },
      { find: "@robotelos/domain/prompt", replacement: here("./lib/robotelos-domain/prompt/model.ts") },
      { find: "@robotelos/domain/model-capabilities", replacement: here("./lib/robotelos-domain/model-capabilities/index.ts") },
      { find: "@robotelos/sdk", replacement: here("./lib/robotelos-sdk/index.ts") },
      { find: "@robotelos/domain", replacement: here("./lib/robotelos-domain/index.ts") },
    ],
  },
  test: {
    include: [
      "app/**/*.test.ts",
      "config/**/*.test.ts",
      "features/**/*.test.ts",
      "lib/**/*.test.{ts,tsx}",
      "components/**/*.test.{ts,tsx}",
    ],
    exclude: ["node_modules", "e2e/**"],
  },
});
