// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import path from "node:path";
import type { NextConfig } from "next";

// The web app lives in ui/; tracing and Turbopack resolve from the repo root.
const repoRoot = path.resolve(process.cwd(), "..");

const config: NextConfig = {
  transpilePackages: ["@robotelos/control-api"],
  outputFileTracingRoot: repoRoot,
  turbopack: { root: repoRoot },
};

export default config;
