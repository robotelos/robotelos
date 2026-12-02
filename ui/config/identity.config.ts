// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/**
 * Browser-visible OIDC issuer URL (Keycloak realm issuer). When set, identity settings link
 * to the provider account console instead of in-app credential forms.
 */
function accountConsoleUrlFromIssuer(issuer: string | undefined): string | null {
  const trimmed = issuer?.trim();
  if (!trimmed) return null;
  const base = trimmed.replace(/\/$/, '');
  return `${base}/account`;
}

const issuer = process.env.NEXT_PUBLIC_OIDC_ISSUER ?? process.env.NEXT_PUBLIC_ROBOTELOS_OIDC_ISSUER;

const identityConfig = {
  oidcIssuer: issuer ?? '',
  accountConsoleUrl: accountConsoleUrlFromIssuer(issuer),
} as const;

export default identityConfig;