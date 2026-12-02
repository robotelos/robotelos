// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { AuthLanding } from "./auth-landing";
import { AuthenticatedConversation } from "./authenticated-conversation";

// Renders the sign-in page for any path and the conversation page for /workspace/<id>/conversations.
export default function PublicRoutes() {
  const pathname = window.location.pathname;
  const content = /^\/workspace\/[^/]+\/conversations\/?$/.test(pathname) ? <AuthenticatedConversation /> : <AuthLanding />;
  return <div className="public-shell">{content}</div>;
}
