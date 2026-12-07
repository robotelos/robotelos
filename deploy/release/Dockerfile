# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Copy-only release image (ADR 0037, decision 16): GoReleaser builds the binaries, this file only
# copies them. No compiler, no RUN, no ENV, no EXPOSE (the charts set the environment).
# Base: INDEX digest of gcr.io/distroless/static-debian12:nonroot (lists linux/amd64 and linux/arm64),
# read on 2026-12-03 with: docker buildx imagetools inspect gcr.io/distroless/static-debian12:nonroot
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
ARG TARGETPLATFORM
ARG APP
COPY $TARGETPLATFORM/$APP /usr/local/bin/app
COPY build/licenses/$APP/ /licenses/
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/app"]
