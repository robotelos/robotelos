# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

FROM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS build
ARG APP
WORKDIR /src
COPY . .
RUN case "$APP" in robotelos|robotelos-control-plane|robotelos-data-plane|robotelos-fleet-agent|robotelos-operator|robotelos-mcp-server|robotelos-chat|robotelos-mcpmock) ;; *) exit 2 ;; esac \
    && CGO_ENABLED=0 go build -mod=readonly -trimpath -o /out/robotelos-app "./cmd/$APP"
RUN go install github.com/google/go-licenses/v2@v2.0.1 \
    && go-licenses save "./cmd/$APP" --save_path /out/licenses/third-party --ignore github.com/robotelos/robotelos \
    && cp LICENSE THIRD_PARTY_NOTICES.md /out/licenses/

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/robotelos-app /app
COPY --from=build /out/licenses /licenses
USER nonroot:nonroot
ENTRYPOINT ["/app"]
