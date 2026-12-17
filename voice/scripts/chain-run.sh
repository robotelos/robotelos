#!/bin/bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Runs inside the build container of chain-e2e.ps1: builds the voice services and starts them
# next to the LiveKit server of the container network (reached as robotelos-chain-lk):
#   the mock Robotelos server (:8788; for the barge-in specs a second one, :8789), fake inference (:8092), the voice gateway (:8090) and the
#   voice caller (:8091). The caller and the mock servers are published to the host.
# The gateway reads ROBOTELOS_VOICE_* (issue #483) and refuses the old names; the caller keeps its own LISTEN and
# GATEWAY_TOKEN and reads the provider settings under the ROBOTELOS_VOICE_ names, so each command sets its own.
set -euo pipefail
# An image that already has the native libraries (CHAIN_IMAGE of chain-e2e.sh) skips the install.
if command -v pkg-config >/dev/null 2>&1 && pkg-config --exists opus opusfile soxr; then
  echo "native libraries present, no install"
else
  apt-get update -qq >/dev/null
  apt-get install -y -qq libopus-dev libopusfile-dev libsoxr-dev pkg-config gcc >/dev/null 2>&1
fi
export CGO_ENABLED=1 GOWORK=off
mkdir -p /out
cd /src && go build -tags voice_native -buildvcs=false -o /out/ ./cmd/voice-gateway ./voice/cmd/voice-caller ./voice/cmd/voice-fakeinference
# The mock server is in the platform module.
cd /src && go build -tags voice_native -buildvcs=false -o /out/robotelos-mockserver ./protocol/cmd/robotelos-mockserver

export LIVEKIT_API_KEY=devkey LIVEKIT_API_SECRET=secret
ROBOTELOS_MOCK_TOKEN=chain-token LISTEN=0.0.0.0:8788 /out/robotelos-mockserver --listen 0.0.0.0:8788 &
if [ "${CHAIN_PROFILE:-verbatim}" = local ]; then
  # The local profile: real speech from a Speaches server on the host, no fake and no cloud.
  # The specs are then judged on what real recognition makes of real speech.
  export ROBOTELOS_VOICE_PROVIDER=speaches ROBOTELOS_VOICE_SPEACHES_URL="${ROBOTELOS_VOICE_SPEACHES_URL:-http://host.docker.internal:8000/v1}" \
    ROBOTELOS_VOICE_STT_LANGUAGE="${ROBOTELOS_VOICE_STT_LANGUAGE:-}"
  LIVEKIT_URL=ws://robotelos-chain-lk:7880 ROBOTELOS_VOICE_LISTEN=0.0.0.0:8090 \
    ROBOTELOS_VOICE_GATEWAY_TOKEN=gw-token ROBOTELOS_ALLOWED_URLS="ws://robotelos-chain:8788/v1/ws${ROBOTELOS_EXTRA_URL:+,$ROBOTELOS_EXTRA_URL}" \
    ROBOTELOS_VOICE_QUIET_MS="${ROBOTELOS_VOICE_QUIET_MS:-900}" /out/voice-gateway &
  GATEWAY_URL=http://127.0.0.1:8090 GATEWAY_TOKEN=gw-token CALLER_TOKEN=caller-token LISTEN=0.0.0.0:8091 /out/voice-caller &
else
  LISTEN=0.0.0.0:8092 /out/voice-fakeinference &
  LIVEKIT_URL=ws://robotelos-chain-lk:7880 ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL=http://127.0.0.1:8092/v1 ROBOTELOS_VOICE_LISTEN=0.0.0.0:8090 \
    ROBOTELOS_VOICE_GATEWAY_TOKEN=gw-token ROBOTELOS_ALLOWED_URLS="ws://robotelos-chain:8788/v1/ws${ROBOTELOS_EXTRA_URL:+,$ROBOTELOS_EXTRA_URL}" ROBOTELOS_VOICE_QUIET_MS=700 /out/voice-gateway &
  ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL=http://127.0.0.1:8092/v1 CALLER_SCRIPT_URL=http://127.0.0.1:8092/_script \
    GATEWAY_URL=http://127.0.0.1:8090 GATEWAY_TOKEN=gw-token CALLER_TOKEN=caller-token LISTEN=0.0.0.0:8091 /out/voice-caller &
  # For the barge-in specs, two more gateway and caller pairs that share the fake inference and a second mock server whose
  # replies come 1.5 s late, so that the answer to something typed over the agent does not join the speech it stops:
  # ROBOTELOS_VOICE_BARGE_IN=on (gateway :8190, caller :8093) and =off (gateway :8290, caller :8094).
  ROBOTELOS_MOCK_TOKEN=chain-token /out/robotelos-mockserver --listen 0.0.0.0:8789 --delay 1500ms &
  for pair in on:8190:8093 off:8290:8094; do
    IFS=: read -r barge gateway caller <<<"$pair"
    ROBOTELOS_VOICE_BARGE_IN=$barge LIVEKIT_URL=ws://robotelos-chain-lk:7880 ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL=http://127.0.0.1:8092/v1 \
      ROBOTELOS_VOICE_LISTEN=0.0.0.0:$gateway \
      ROBOTELOS_VOICE_GATEWAY_TOKEN=gw-token ROBOTELOS_ALLOWED_URLS=ws://robotelos-chain:8788/v1/ws,ws://robotelos-chain:8789/v1/ws ROBOTELOS_VOICE_QUIET_MS=700 /out/voice-gateway &
    ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL=http://127.0.0.1:8092/v1 CALLER_SCRIPT_URL=http://127.0.0.1:8092/_script \
      GATEWAY_URL=http://127.0.0.1:$gateway GATEWAY_TOKEN=gw-token CALLER_TOKEN=caller-token LISTEN=0.0.0.0:$caller /out/voice-caller &
  done
fi
echo "chain ready"
wait
