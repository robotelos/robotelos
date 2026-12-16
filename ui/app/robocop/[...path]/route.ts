// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { proxyRoboCoPRequest } from "@/lib/robocop-proxy";

// A stream must never be cached or prerendered.
export const dynamic = "force-dynamic";

export const GET = (request: Request) => proxyRoboCoPRequest(request);
export const POST = (request: Request) => proxyRoboCoPRequest(request);
