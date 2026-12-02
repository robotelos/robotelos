// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { proxyMcopRequest } from "@/lib/mcop-proxy";

// A stream must never be cached or prerendered.
export const dynamic = "force-dynamic";

export const GET = (request: Request) => proxyMcopRequest(request);
export const POST = (request: Request) => proxyMcopRequest(request);
