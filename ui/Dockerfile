# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# The web UI as one image. Build from the repository root:
#   docker build -f ui/Dockerfile -t robotelos-ui:dev .
# The API address and the public origin are read at start (ROBOTELOS_WEB_API_URL, ROBOTELOS_WEB_ORIGIN).
FROM node:25-bookworm-slim@sha256:81db02c4b671288a03915da9534dbd54f96d0e7c24d80ccc54f5b36b2e684370
RUN corepack enable
WORKDIR /src
COPY . .
# The UI imports the TypeScript client of the Control API, whose dist/ is built, not committed. pnpm copies this
# file: dependency into ui/node_modules at install time, so it has to be built first.
RUN if [ -f /src/sdk/control-api-ts/package.json ]; then \
      cd /src/sdk/control-api-ts \
      && pnpm install --frozen-lockfile --config.strict-dep-builds=false \
      && pnpm build; \
    fi
WORKDIR /src/ui
# Agents the playground offers when the control plane's agents cannot be answered, as a JSON array of {id, name}.
# Next.js fixes NEXT_PUBLIC_ values into the build; empty keeps the normal behaviour.
ARG NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS=""
ENV NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS=$NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS
RUN pnpm install --frozen-lockfile --config.strict-dep-builds=false && pnpm build
ENV NODE_ENV=production
EXPOSE 3000
USER node
# Next.js is started directly: going through pnpm made the container download pnpm at every start.
CMD ["node", "node_modules/next/dist/bin/next", "start", "-p", "3000", "-H", "0.0.0.0"]
