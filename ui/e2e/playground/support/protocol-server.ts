// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { createHmac } from "node:crypto";
import { readFileSync } from "node:fs";

// The gateway (the data plane in its gateway role, with the mock agent) that scripts/ui-e2e.ps1 starts for the browser tests.
// It takes the conversation tokens the control plane issues: HS256 with the secret of a file, an issuer and an audience, which
// `mint` signs with. The UI's /robocop proxy reaches it at ROBOTELOS_PROTOCOL_URL, which playwright.config.ts gives the Next.js server
// from the same port.
//
// These tests used to build and start protocol/cmd/robotelos-protocol-server, an in-memory server that is no longer in the
// repository (the gateway needs PostgreSQL). Without the stack of scripts/ui-e2e.ps1 they skip and say so.
// TODO: a protocol server that starts without PostgreSQL (in memory, mock agent, the control plane's tokens) would let the
// `gateway` project run without the stack again.

const secretFile = process.env.ROBOTELOS_E2E_PROTOCOL_JWT_SECRET_FILE;
const issuer = process.env.ROBOTELOS_E2E_PROTOCOL_JWT_ISSUER ?? "robotelos-control";
const audience = process.env.ROBOTELOS_E2E_PROTOCOL_JWT_AUDIENCE ?? "robotelos-gateway";
/** The environment and the fleet of the gateway: a token is accepted only with both in its audience. playwright.config.ts gives
 * the same values to the Next.js server (ROBOTELOS_PROTOCOL_ENVIRONMENT, ROBOTELOS_PROTOCOL_FLEET_ID) and scripts/ui-e2e.ps1 to
 * the gateway. */
export const gatewayEnvironment = process.env.ROBOTELOS_E2E_PROTOCOL_ENVIRONMENT ?? "dev";
export const gatewayFleetId = process.env.ROBOTELOS_E2E_PROTOCOL_FLEET_ID ?? "00000000-0000-4000-8000-00000000e2e0";

/** Whether the gateway of scripts/ui-e2e.ps1 is there to talk to. */
export const gatewayAvailable = Boolean(secretFile && process.env.ROBOTELOS_E2E_PROTOCOL_PORT);
export const gatewayMissing =
  "needs the gateway that scripts/ui-e2e.ps1 starts (ROBOTELOS_E2E_PROTOCOL_PORT and ROBOTELOS_E2E_PROTOCOL_JWT_SECRET_FILE are not set): " +
  "run `pwsh scripts/ui-e2e.ps1 --project=playground`";

const b64 = (v: unknown) => Buffer.from(JSON.stringify(v)).toString("base64url");

/** mint signs a conversation token as the control plane does: the participant, the account, the issuer, the audience of the
 * gateway's environment and fleet, and an expiry. */
export function mint(participant: string, account: string, ttlSeconds = 3600): { accessToken: string; expiresAt: string; participantId: string; accountId: string } {
  if (!secretFile) throw new Error(gatewayMissing);
  const secret = readFileSync(secretFile, "utf8").trim(); // the control plane and the gateway trim the file too
  const iat = Math.floor(Date.now() / 1000);
  const exp = iat + ttlSeconds;
  const signing = `${b64({ alg: "HS256", typ: "JWT" })}.${b64({ iss: issuer, aud: `${audience}:${gatewayEnvironment}:${gatewayFleetId}`, sub: participant, account, name: participant, iat, exp })}`;
  const accessToken = `${signing}.${createHmac("sha256", secret).update(signing).digest("base64url")}`;
  return { accessToken, expiresAt: new Date(exp * 1000).toISOString(), participantId: participant, accountId: account };
}
