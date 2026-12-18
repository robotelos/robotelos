// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package gatewaycmd is the logic of the voice-gateway command (main: cmd/voice-gateway). The voice gateway is
// a control API that starts a voice session for
// a Robotelos conversation, joins a LiveKit room as the agent and carries speech between the
// room and the conversation. Speech recognition and synthesis go through LiveKit Inference.
//
// Configuration is by environment, never by file:
//
//	LIVEKIT_URL, LIVEKIT_API_KEY, LIVEKIT_API_SECRET   the LiveKit project (LiveKit's own names)
//	ROBOTELOS_VOICE_LIVEKIT_PUBLIC_URL                 what a browser uses to reach LiveKit (default LIVEKIT_URL)
//	ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL              the inference gateway (default: LiveKit Cloud's)
//	ROBOTELOS_URL                                      the Robotelos server, for example http://host.docker.internal:8787
//	ROBOTELOS_TRANSPORT                                ws, grpc or sse, to use exactly that transport at ROBOTELOS_URL (default: discover)
//	ROBOTELOS_VOICE_LISTEN                             address of the control API (default 127.0.0.1:8090; ":8090" inside the container)
//	ROBOTELOS_VOICE_GATEWAY_TOKEN                      shared secret callers present as a bearer token (required unless
//	                                                   ROBOTELOS_VOICE_GATEWAY_INSECURE)
//	ROBOTELOS_VOICE_GATEWAY_INSECURE                   true, 1, t or TRUE: no token, for a closed local experiment only (no loopback
//	                                                   check); default false; a value strconv.ParseBool refuses, such as yes, stops
//	                                                   the start (exit 2)
//	ROBOTELOS_ALLOWED_URLS                             comma separated Robotelos addresses a request may name in robotelos_url (default: none)
//	ROBOTELOS_VOICE_PROVIDER                           livekit-inference (default) or speaches, the local provider
//	                                                   (ROBOTELOS_VOICE_SPEACHES_URL, ROBOTELOS_VOICE_SPEACHES_API_KEY, see package provider)
//	ROBOTELOS_VOICE_STT_MODEL, ROBOTELOS_VOICE_STT_LANGUAGE, ROBOTELOS_VOICE_TTS_MODEL, ROBOTELOS_VOICE_TTS_VOICE
//	                                                   defaults of the provider (deepgram/nova-3, cartesia/sonic-2, or the Speaches models)
//	ROBOTELOS_VOICE_QUIET_MS                           silence that ends a turn (default 900; a value that is not a positive
//	                                                   whole number is ignored)
//	ROBOTELOS_VOICE_BARGE_IN                           on or off (default): hold the agent's speech so that it can be interrupted
//	VOICE_USAGE_DATABASE_URL                           the data database as robotelos_voice (insert only): finished calls of an
//	                                                   account are recorded as voice minutes (needs ROBOTELOS_VOICE_GATEWAY_TOKEN)
//	VOICE_ENVIRONMENT                                  dev, stg or prod: the environment named on each recorded call
//
// The names before issue #483 (GATEWAY_TOKEN, GATEWAY_INSECURE, LISTEN, QUIET_MS, BARGE_IN, VOICE_PROVIDER, STT_MODEL,
// STT_LANGUAGE, TTS_MODEL, TTS_VOICE, SPEACHES_URL, SPEACHES_API_KEY, LIVEKIT_PUBLIC_URL, LIVEKIT_INFERENCE_URL) have no
// alias: one still set stops the start and the message names its new name (ADR 0047, decision 5).
//
// An error in this configuration exits 2 (ADR 0045, decision 5); a failure after it, such as
// ROBOTELOS_VOICE_LISTEN in use, exits 1.
package gatewaycmd
