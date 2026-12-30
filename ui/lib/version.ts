// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The version the UI was built for. The one source is NEXT_PUBLIC_ROBOTELOS_VERSION, which ui/Dockerfile sets from its
// required VERSION build argument before `next build`; Next.js fixes it into the server and the browser bundle alike, so the
// root layout's <meta name="robotelos-version"> and the sign-in footer show the same value. A build without it says "dev".
// The variable must be read by its full literal name: Next.js replaces only that spelling.
export const robotelosVersion: string = process.env.NEXT_PUBLIC_ROBOTELOS_VERSION || "dev";
