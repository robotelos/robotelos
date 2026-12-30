# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# The web UI image (issue #660, plan R5.4). Build from the repository root:
#   docker build -f ui/Dockerfile --build-arg VERSION=0.0.0-dev --build-arg REVISION=$(git rev-parse HEAD) \
#     --build-arg CREATED=$(date -u +%Y-%m-%dT%H:%M:%SZ) -t robotelos-ui:dev .
# VERSION, REVISION and CREATED are required; the build fails when one is empty.
# The API address and the public origin are read at start (ROBOTELOS_WEB_API_URL, ROBOTELOS_WEB_ORIGIN).
# The build stage runs once, on the platform of the builder ($BUILDPLATFORM), also for an image of several platforms: its
# output is JavaScript and data, the same for each. check-native-files.mjs proves that and fails the build on a native
# file (*.node, *.so, ELF). The runtime stage is the one of the target platform and runs no command at build time, so an
# arm64 image needs no emulation.

FROM --platform=$BUILDPLATFORM node:26-bookworm-slim@sha256:91800df00693b328158b9ed5ed77eb28d63afdba500fed37789eed57dc17e214 AS build
# Node 25 and later ship no corepack; a pinned corepack provides pnpm at the version and sha512 of the packageManager
# field of ui/package.json and sdk/control-api-ts/package.json. The corepack tarball is fetched, checked against the
# sha512 of corepack@0.37.0 on the npm registry, and installed from the checked file.
RUN cd /tmp && npm pack --silent corepack@0.37.0 \
    && echo "514c0655b4f1ef3deda2b51d2625ee957ca16d4e53d4a0a95da984e6897408ea0ed7bf9bae97f6ea3cb97a166f1b42e8e2d8f6291235fdcee8424858196ad38b  corepack-0.37.0.tgz" | sha512sum -c - \
    && npm install --global --no-fund --no-audit ./corepack-0.37.0.tgz && rm corepack-0.37.0.tgz && corepack enable
WORKDIR /src
# Only what the UI needs: the UI and the TypeScript client of the Control API (its dist/ is built, not committed; pnpm
# copies this file: dependency into ui/node_modules at install time, so it is built first).
COPY sdk/control-api-ts sdk/control-api-ts
RUN cd sdk/control-api-ts && pnpm install --frozen-lockfile --config.strict-dep-builds=false && pnpm build
COPY ui/package.json ui/pnpm-lock.yaml ui/pnpm-workspace.yaml ui/
RUN cd ui && pnpm install --frozen-lockfile --config.strict-dep-builds=false
COPY ui ui
# ui/styles/robotelos-brand.css imports the design tokens.
COPY design/robotelos-design-system/tokens design/robotelos-design-system/tokens
WORKDIR /src/ui
ARG VERSION
ARG REVISION
ARG CREATED
RUN : "${VERSION:?the build argument VERSION is required}" "${REVISION:?the build argument REVISION is required}" \
      "${CREATED:?the build argument CREATED is required}"
# The one source of the version the page shows (lib/version.ts): Next.js fixes NEXT_PUBLIC_ values into the build.
ENV NEXT_PUBLIC_ROBOTELOS_VERSION=${VERSION}
# Agents the playground offers when the control plane's agents cannot be answered, as a JSON array of {id, name}.
# Public: it ends up in the browser bundle, so no secret may be passed this way. Empty keeps the normal behaviour.
ARG NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS=""
ENV NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS=${NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS}
ENV NEXT_TELEMETRY_DISABLED=1
RUN pnpm build
RUN node scripts/check-native-files.mjs .next/standalone
# Every production package of ui/ and sdk/control-api-ts/ is under an allowed licence (ADR 0008, decision 4).
RUN pnpm licenses list --prod --json > /tmp/licenses.json \
    && node scripts/check-licenses.mjs /tmp/licenses.json \
    && (cd ../sdk/control-api-ts && pnpm licenses list --prod --json) > /tmp/licenses-sdk.json \
    && node scripts/check-licenses.mjs /tmp/licenses-sdk.json
# The licence texts of the production packages (sdk/control-api-ts's included); fails on a package without one.
RUN node scripts/collect-licenses.mjs /tmp/licenses.json /out/licenses/npm \
    && mkdir -p /out/cache
# The project's own licence, next to the package licences (the runtime stage copies nothing from the build context).
COPY LICENSE /out/licenses/LICENSE

FROM node:26-bookworm-slim@sha256:91800df00693b328158b9ed5ed77eb28d63afdba500fed37789eed57dc17e214
ARG VERSION
ARG REVISION
ARG CREATED
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 HOSTNAME=0.0.0.0 PORT=3000
WORKDIR /app
# The traced server (ui/server.js with only the node_modules it needs), then the static assets and public/ next to it.
# Owned by root, so the process cannot change its own code; only the cache folder belongs to the runtime user.
COPY --from=build /src/ui/.next/standalone/ /app/
COPY --from=build /src/ui/.next/static /app/ui/.next/static
COPY --from=build /src/ui/public /app/ui/public
COPY --from=build --chown=1000:1000 /out/cache /app/ui/.next/cache
COPY --from=build /out/licenses /licenses
LABEL org.opencontainers.image.title=robotelos-ui \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.source=https://github.com/robotelos/robotelos \
      org.opencontainers.image.licenses=Apache-2.0 \
      org.opencontainers.image.created="${CREATED}"
EXPOSE 3000
USER 1000:1000
CMD ["node", "ui/server.js"]
