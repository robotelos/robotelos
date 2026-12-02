// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
// Shape of the props the profile settings read (Keycloak today, not Supabase).

export type OAuthProviderId = string;

const authConfig = {
  providers: {
    password: false,
    magicLink: false,
    otp: false,
    oAuth: [] as OAuthProviderId[],
  },
  enableIdentityLinking: false,
} as const;

export default authConfig;