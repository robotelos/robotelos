#!/bin/bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# The end to end suite over a call, locally and without LiveKit Cloud, in containers: a LiveKit
# server, the mock Robotelos server, fake speech services, the voice gateway and the voice caller.
# The runner (robotelos-e2e) runs on this machine and speaks the specs through the caller.
#
#   voice/scripts/chain-e2e.sh        up, run, down (what CI does)
#   voice/scripts/chain-e2e.sh up     start the stack and leave it running (the inner loop)
#   voice/scripts/chain-e2e.sh run    run the specs against a running stack, as often as you like
#   voice/scripts/chain-e2e.sh down   stop it
#   voice/scripts/chain-e2e.sh stop-repeat [K]  run only the barge-in spec stop, K times (default 30), with ROBOTELOS_VOICE_BARGE_IN=on
#                                     against a running stack, to measure its failure rate
#   voice/scripts/chain-e2e.sh unheard [--k 10]  run only the unheard-answer specs (chain-specs-unheard) against a running
#                                     stack, by voice with ROBOTELOS_VOICE_BARGE_IN=off; extra arguments go to the runner
#   voice/scripts/chain-e2e.sh addressed   run only the specs of a call of two people (chain-specs-addressed, see
#                                     addressed_must_fail) against a running stack; part of run in the verbatim profile
#
# The barge-in specs (chain-specs-bargein) run in the verbatim profile only: by text, by voice with ROBOTELOS_VOICE_BARGE_IN=on
# (must pass) and by voice with ROBOTELOS_VOICE_BARGE_IN=off (interrupt and typed must fail on agent_quiet_within_ms only, stop and
# noise on agent_paused_and_resumed only; choice must pass, an open choice is not interrupted either way). All three
# use a second mock server (:8789) whose replies come 1.5 s late.
#
# The unheard-answer specs (chain-specs-unheard: unheard and its control heard) run by voice with ROBOTELOS_VOICE_BARGE_IN=off against the
# same late mock server, verbatim profile only, and must all pass: an answer spoken while the question still plays is not
# taken, the agent asks again, and the answer after the question was heard is taken. Each spec states ROBOTELOS_VOICE_BARGE_IN=off in its
# use_case.
#
# CHAIN_PROFILE=local uses real speech from a Speaches server on the host (ROBOTELOS_VOICE_SPEACHES_URL, default
# http://host.docker.internal:8000/v1; the models of voice/README.md must be downloaded) instead of the
# fake speech services. Specs that match exact words may then fail on what recognition made of the speech.
# ROBOTELOS_VOICE_STT_LANGUAGE and ROBOTELOS_VOICE_QUIET_MS are passed to the container as well. The names before issue
# #483 (SPEACHES_URL, STT_LANGUAGE, QUIET_MS) stop the script, so that a setting is never dropped unnoticed. No CI job
# runs CHAIN_PROFILE=local.
# ROBOTELOS_EXTRA_URL (for example ws://host.docker.internal:8791/v1/ws, a goal agent from "robotelos dev up") is added to
# the addresses the voice gateway may call, so the runner can target a real agent instead of the mock.
#
# Needs Docker and Go. The tokens are fixed test values of this closed setup.
set -euo pipefail
here="$(cd "$(dirname "$0")" && { pwd -W 2>/dev/null || pwd; })"
root="$(cd "$here/../.." && pwd -W 2>/dev/null || pwd)"
export MSYS_NO_PATHCONV=1
# CHAIN_NET, CHAIN_NAME, CHAIN_LK_NAME, CHAIN_IMAGE and CHAIN_PORT_<container port> let a second stack run next to the default one
# (own network, container names and host ports). Inside the network the containers keep the aliases robotelos-chain and
# robotelos-chain-lk, so the addresses of chain-run.sh and --voice-robotelos-url stay. The defaults are the stack of CI.
net="${CHAIN_NET:-robotelos-chain-net}"
name="${CHAIN_NAME:-robotelos-chain}" lk="${CHAIN_LK_NAME:-robotelos-chain-lk}" image="${CHAIN_IMAGE:-golang:1.25-bookworm}"
p8788="${CHAIN_PORT_8788:-8788}" p8789="${CHAIN_PORT_8789:-8789}" p8091="${CHAIN_PORT_8091:-8091}" p8093="${CHAIN_PORT_8093:-8093}" p8094="${CHAIN_PORT_8094:-8094}"

export ROBOTELOS_E2E_TOKEN=chain-token ROBOTELOS_E2E_CALLER_TOKEN=caller-token
common=(--url ws://127.0.0.1:$p8788/v1/ws --transport ws --agent mock --quiet 2s --first-wait 30s --environment "${CHAIN_ENV:-local}")
tmp="$(cd "${TMPDIR:-/tmp}" && { pwd -W 2>/dev/null || pwd; })"

up() {
  local pair old new
  for pair in SPEACHES_URL:ROBOTELOS_VOICE_SPEACHES_URL STT_LANGUAGE:ROBOTELOS_VOICE_STT_LANGUAGE QUIET_MS:ROBOTELOS_VOICE_QUIET_MS; do
    old="${pair%%:*}" new="${pair#*:}"
    # Only the name is printed, never the value.
    if [ -n "$(printf '%s' "${!old:-}" | tr -d '[:space:]')" ]; then
      echo "$old was renamed to $new; set $new and remove $old" >&2
      exit 2
    fi
  done
  docker network create "$net" >/dev/null 2>&1 || true
  docker rm -f "$lk" "$name" >/dev/null 2>&1 || true
  docker run -d --name "$lk" --network "$net" --network-alias robotelos-chain-lk livekit/livekit-server:v1.8.4 --dev --bind 0.0.0.0 >/dev/null
  docker run -d --name "$name" --network "$net" --network-alias robotelos-chain -p "127.0.0.1:$p8788:8788" -p "127.0.0.1:$p8789:8789" \
    -p "127.0.0.1:$p8091:8091" -p "127.0.0.1:$p8093:8093" -p "127.0.0.1:$p8094:8094" \
    -v "$root:/src" -v robotelos-voice-gomod:/go/pkg/mod -e GOTOOLCHAIN=auto -e CHAIN_PROFILE="${CHAIN_PROFILE:-verbatim}" \
    -e ROBOTELOS_VOICE_SPEACHES_URL -e ROBOTELOS_VOICE_STT_LANGUAGE -e ROBOTELOS_VOICE_QUIET_MS -e ROBOTELOS_EXTRA_URL \
    "$image" bash /src/voice/scripts/chain-run.sh >/dev/null
  local deadline=$((SECONDS + 480))
  until docker logs "$name" 2>&1 | grep -q 'chain ready'; do
    if (( SECONDS > deadline )); then docker logs "$name"; echo "the chain did not come up" >&2; exit 1; fi
    if ! docker ps -q --filter "name=^/?$name\$" | grep -q .; then docker logs "$name"; echo "the chain stopped" >&2; exit 1; fi
    sleep 3
  done
  sleep 3
}

down() {
  docker rm -f "$name" "$lk" >/dev/null 2>&1 || true
  docker network rm "$net" >/dev/null 2>&1 || true
}

e2e() { (cd "$root" && go run ./runtime/cmd/robotelos-e2e "$@"); }

# The barge-in specs by voice against one of the extra pairs: bargein_voice <caller port> <report file>.
bargein_voice() {
  rm -f "$2"
  e2e "${common[@]}" --url "ws://127.0.0.1:$p8789/v1/ws" --channel voice --caller-url "http://127.0.0.1:$1" --voice-robotelos-url ws://robotelos-chain:8789/v1/ws \
    --listen 10s --specs "$here/chain-specs-bargein" --out "$2"
}

# The unheard-answer specs (chain-specs-unheard) by voice against the ROBOTELOS_VOICE_BARGE_IN=off pair (caller :8094, the late mock
# server :8789): every spec must pass. Extra arguments go to the runner, for example --k 10.
unheard_voice() {
  e2e "${common[@]}" --url "ws://127.0.0.1:$p8789/v1/ws" --channel voice --caller-url "http://127.0.0.1:$p8094" --voice-robotelos-url ws://robotelos-chain:8789/v1/ws \
    --listen 10s --specs "$here/chain-specs-unheard" "$@"
}

quiet_of() { grep -o '"quiet_after_onset_ms": *[0-9.]*' "$1" 2>/dev/null || echo 'quiet_after_onset_ms not measured'; }

# The control: with barge-in off every barge-in spec but choice must fail, each on its one expected criterion and on
# nothing else, and choice must pass. A wrong verdict, a missing or unknown spec, another failed finding (agent_said too), a criterion that was not checked or a
# run that could not be made proves nothing and fails the chain.
bargein_off_must_fail() {
  local out code=0
  out="$(bargein_voice "$p8094" "$tmp/robotelos-chain-bargein-off.json")" || code=$?
  printf '%s
' "$out"
  quiet_of "$tmp/robotelos-chain-bargein-off.json"
  # The printed report has one line per spec and under it each failed finding, and an error as "error:", on a line
  # indented by eight spaces.
  if (( code != 0 )) && printf '%s
' "$out" | tr -d '' | awk '
    BEGIN {
      want["interrupt"] = "^        agent_quiet_within_ms: (the agent was quiet |the time to quiet was not measured)"
      want["stop"] = "^        agent_paused_and_resumed: the agent paused [0-9]+ ms after "
      want["noise"] = want["stop"]
      want["typed"] = want["interrupt"]
    }
    /^        / { if (!(spec in want) || $0 !~ want[spec]) bad = 1; else found[spec]++; next }
    / runs passed, / {
      spec = $2
      if (spec in want && $1 == "FAIL" && $0 ~ / 0 of 1 runs passed, 0 criteria not checked, /) seen[spec]++
      else if (spec == "choice" && $1 == "PASS" && $0 ~ / 1 of 1 runs passed, 0 criteria not checked, /) seen[spec]++
      else { bad = 1; spec = "" }
      next
    }
    { spec = "" }
    END {
      for (s in want) if (seen[s] != 1 || found[s] != 1) bad = 1
      if (seen["choice"] != 1) bad = 1
      exit bad
    }'; then
    echo 'as expected: choice passed, every other spec failed on its expected criterion only'
    return 0
  fi
  echo "with ROBOTELOS_VOICE_BARGE_IN=off choice must pass and every other spec fail on its expected criterion only (exit $code)" >&2
  return 1
}

# The specs of robotelos/robotelos#712 (chain-specs-addressed) by voice over a real call of two people: the voice caller lets the
# other person join the room (caller.RoomCall). Today every line on the call is the agent's, so the result must be the takes-all world
# of addressedTable in runtime/internal/evalkit/e2e/addressed_test.go (a test there holds the lines of want below equal to it): every
# negative fails on exactly those criteria and on nothing else, alone passes. A wrong verdict, another finding, a missing or unknown
# spec, an error line (a line of the other person that was not heard is one), a criterion not checked or a run that could not be made
# fails the chain.
addressed_must_fail() {
  local out code=0
  out="$(e2e "${common[@]}" --channel voice --caller-url "http://127.0.0.1:$p8091" --voice-robotelos-url ws://robotelos-chain:8788/v1/ws \
    --listen 10s --specs "$here/chain-specs-addressed" --out "$tmp/robotelos-chain-addressed.json")" || code=$?
  printf '%s\n' "$out"
  if printf '%s\n' "$out" | tr -d '\r' | awk '
    BEGIN {
      want["side-talk"] = "agent_messages_at_most user_messages"
      want["other-person"] = "agent_messages_at_most answers_recorded obligation_open user_messages"
      want["follow-up"] = "agent_messages_at_most user_messages"
      want["near-miss"] = "agent_messages_at_most user_messages"
      want["alone"] = ""
    }
    /^        / {
      if (!(spec in want)) { bad = 1; next }
      line = substr($0, 9); kind = line; sub(/:.*/, "", kind)
      if (kind == "error" || kind == "note" || kind ~ / /) { bad = 1; next }
      if (!((spec, kind) in got)) { got[spec, kind] = 1; kinds[spec] = kinds[spec] " " kind }
      next
    }
    / runs passed, / {
      spec = $2
      if (!(spec in want) || (spec in seen)) { bad = 1; spec = ""; next }
      verdict = (want[spec] == "") ? "PASS" : "FAIL"
      passed = (want[spec] == "") ? 1 : 0
      if ($1 != verdict || $0 !~ (" " passed " of 1 runs passed, 0 criteria not checked, ")) bad = 1
      seen[spec] = 1
      next
    }
    { spec = "" }
    END {
      for (s in want) {
        if (!(s in seen)) { bad = 1; continue }
        n = split(kinds[s], k, " "); m = split(want[s], w, " ")
        if (n != m) bad = 1
        for (i = 1; i <= m; i++) if (!((s, w[i]) in got)) bad = 1
      }
      exit bad
    }'; then
    echo 'as expected: alone passed, every other addressed spec failed on exactly the criteria of the takes-all world'
    return 0
  fi
  echo "the addressed specs must give the takes-all world of addressedTable: alone passes, the others fail on exactly their criteria (exit $code)" >&2
  return 1
}

run() {
  local voice=(--channel voice --caller-url "http://127.0.0.1:$p8091" --voice-robotelos-url ws://robotelos-chain:8788/v1/ws --listen 10s)
  # The thresholds of the environment (CHAIN_ENV, default local) are in budgets.json: a run over a ceiling fails. local is a laptop on a CPU
  # with local speech models; stg is what a cloud setup is held to. The stg numbers come from the research guide of the plan and are not measured.
  voice+=(--budgets "$here/budgets.json")
  local status=0
  echo '--- text'
  e2e "${common[@]}" --specs "$here/chain-specs" --out "$tmp/robotelos-chain-text.json" || status=1
  echo '--- voice'
  e2e "${common[@]}" "${voice[@]}" --specs "$here/chain-specs" --out "$tmp/robotelos-chain-voice.json" || status=1
  echo '--- voice only scenarios (hang up and call again)'
  e2e "${common[@]}" "${voice[@]}" --specs "$here/chain-specs-voice" || status=1
  echo '--- voice against the text run as the baseline'
  e2e "${common[@]}" "${voice[@]}" --specs "$here/chain-specs" --baseline "$tmp/robotelos-chain-text.json" || status=1
  if [ "${CHAIN_PROFILE:-verbatim}" = verbatim ]; then
    echo '--- barge-in: text'
    e2e "${common[@]}" --url "ws://127.0.0.1:$p8789/v1/ws" --specs "$here/chain-specs-bargein" || status=1
    echo '--- barge-in: voice with ROBOTELOS_VOICE_BARGE_IN=on'
    bargein_voice "$p8093" "$tmp/robotelos-chain-bargein-on.json" || status=1
    quiet_of "$tmp/robotelos-chain-bargein-on.json"
    echo '--- barge-in: voice with ROBOTELOS_VOICE_BARGE_IN=off, the control'
    bargein_off_must_fail || status=1
    echo '--- unheard answers: voice with ROBOTELOS_VOICE_BARGE_IN=off, every spec must pass'
    unheard_voice || status=1
    echo '--- addressed speech: a call of two people by voice, the takes-all world of today'
    addressed_must_fail || status=1
  fi
  return $status
}

# Only the stop spec, K times, run like the ROBOTELOS_VOICE_BARGE_IN=on pass of bargein_voice, against a running stack.
# The runner prints "N of K runs passed" and its exit code is ours.
stop_repeat() {
  local k="${1:-30}" d specs
  case "$k" in
    ''|*[!0-9]*) echo "stop-repeat: K must be a whole number of at least 1, got '$k'" >&2; return 2 ;;
  esac
  if (( 10#$k < 1 )); then echo "stop-repeat: K must be a whole number of at least 1, got '$k'" >&2; return 2; fi
  if [ "${CHAIN_PROFILE:-verbatim}" != verbatim ]; then
    echo "stop-repeat needs the full stack (CHAIN_PROFILE=verbatim); the barge-in pairs on :8789 and :8093 do not exist with CHAIN_PROFILE=${CHAIN_PROFILE}" >&2
    return 2
  fi
  d="$(mktemp -d)"
  trap "rm -rf '$d'" EXIT
  cp "$here/chain-specs-bargein/stop.json" "$d/"
  specs="$d"
  if command -v cygpath >/dev/null 2>&1; then specs="$(cygpath -m "$d")"; fi
  e2e "${common[@]}" --url "ws://127.0.0.1:$p8789/v1/ws" --channel voice --caller-url "http://127.0.0.1:$p8093" \
    --voice-robotelos-url ws://robotelos-chain:8789/v1/ws --listen 10s --specs "$specs" --k "$k"
}

case "${1:-all}" in
  up) up ;;
  run) run ;;
  down) down ;;
  all) trap down EXIT; up; run ;;
  stop-repeat) stop_repeat "${2:-30}" ;;
  unheard) shift; unheard_voice "$@" ;;
  addressed) addressed_must_fail ;;
  *) echo "usage: $0 [up|run|down|all|stop-repeat [K]|unheard [runner arguments]|addressed]" >&2; exit 2 ;;
esac
