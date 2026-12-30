#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

password="$(openssl rand -hex 24)"
sudo tee /etc/asterisk/http.conf >/dev/null <<'EOF'
[general]
enabled = yes
bindaddr = 127.0.0.1
bindport = 8088
EOF
sudo tee /etc/asterisk/ari.conf >/dev/null <<EOF
[general]
enabled = yes
[mixer-lab]
type = user
read_only = no
password = ${password}
EOF
sudo tee /etc/asterisk/pjsip.conf >/dev/null <<'EOF'
[lab-udp]
type = transport
protocol = udp
bind = 127.0.0.1:5068
[lab-endpoint]
type = endpoint
transport = lab-udp
context = robotelos-lab
disallow = all
allow = ulaw
direct_media = no
[lab-identify]
type = identify
endpoint = lab-endpoint
match = 127.0.0.1
EOF
sudo tee /etc/asterisk/extensions.conf >/dev/null <<'EOF'
[robotelos-lab]
exten => _7.,1,Answer()
same => n,Stasis(lab-${EXTEN})
same => n,Hangup()
EOF
# The notice of the lab, a 400 Hz tone, in English only.
tone="$(mktemp)"
go run ./voice/asterisk/cmd/notice-tone "$tone"
sudo install -D -m 0644 "$tone" /usr/share/asterisk/sounds/en/robotelos-notice.sln
sudo systemctl restart asterisk
export ROBOTELOS_TEST_ASTERISK_ARI=http://127.0.0.1:8088/ari
export ROBOTELOS_TEST_ASTERISK_RTP_HOST=127.0.0.1
export ROBOTELOS_TEST_ASTERISK_SIP="${ROBOTELOS_TEST_ASTERISK_SIP:-127.0.0.1:5068}"
# The test log names the exact server binary.
digest="$(sha256sum "$(command -v asterisk)" | cut -d' ' -f1)"
export ROBOTELOS_TEST_ASTERISK_DIGEST="sha256:$digest"
export ROBOTELOS_TEST_ASTERISK_ARI_USER=mixer-lab
export ROBOTELOS_TEST_ASTERISK_ARI_PASSWORD="$password"
curl --silent --show-error --fail --retry 5 --retry-connrefused --retry-max-time 15 \
  --user "mixer-lab:$password" "$ROBOTELOS_TEST_ASTERISK_ARI/asterisk/info" >/dev/null
sound="$(curl --silent --show-error --fail --user "mixer-lab:$password" "$ROBOTELOS_TEST_ASTERISK_ARI/sounds/robotelos-notice")"
if ! grep -Eq '"language":[[:space:]]*"en"' <<<"$sound"; then
  echo "Asterisk does not list the notice sound in en: $sound" >&2
  exit 1
fi
export ROBOTELOS_TEST_TELEPHONY_EVIDENCE="${ROBOTELOS_TEST_TELEPHONY_EVIDENCE:-$RUNNER_TEMP/telephony-evidence.json}"
test_log="$(mktemp)"
go test -tags integration ./voice/asterisk -run '^Test(ExternalMediaMixer|ExternalMediaMixerWithNativeTransport|ParticipationOnExternalMediaMixer|MembersShowAnAttachAtOnce|NoSecondAssistantOnTheMixer|TheSearchRemovesALeftoverOnTheMixer|SIPCallMixer|ListNamesOnlyOurAssistantNextToSIPPeople|NativeGatewayInSIPCall|TheBridgePlaysTheNotice|ANoticeInAMissingLanguageIsRefused|ALostEventStreamMeansNoNotice|AStoppedNoticeReportsItsState)$' -v -count=1 | tee "$test_log"
# go test also succeeds when a test is skipped or no longer matches the pattern.
for name in TestExternalMediaMixerWithNativeTransport TestParticipationOnExternalMediaMixer \
  TestMembersShowAnAttachAtOnce TestNoSecondAssistantOnTheMixer TestTheSearchRemovesALeftoverOnTheMixer \
  TestListNamesOnlyOurAssistantNextToSIPPeople TestTheBridgePlaysTheNotice TestANoticeInAMissingLanguageIsRefused \
  TestALostEventStreamMeansNoNotice TestAStoppedNoticeReportsItsState; do
  if ! grep -q "^--- PASS: $name " "$test_log"; then
    echo "$name did not run and pass" >&2
    exit 1
  fi
done
# The built participation process against this Asterisk. pgtest starts its own PostgreSQL, which needs Docker (the CI host has it).
process_log="$(mktemp)"
go test -tags integration ./runtime/participation/participationapp -run '^TestTheProcessCleansUpOnTheRealAsterisk$' -v -count=1 | tee "$process_log"
if ! grep -q "^--- PASS: TestTheProcessCleansUpOnTheRealAsterisk " "$process_log"; then
  echo "TestTheProcessCleansUpOnTheRealAsterisk did not run and pass" >&2
  exit 1
fi
go run ./evalkit/cmd/robotelos-e2e telephony --require-admission "$ROBOTELOS_TEST_TELEPHONY_EVIDENCE" | tee "${ROBOTELOS_TEST_TELEPHONY_GRADE:-$RUNNER_TEMP/telephony-grade.json}"
