// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build xphone_spike

// Package xphonespike is the time-boxed feasibility spike of robotelos/robotelos#687: it drives two
// github.com/x-phone/xphone-go phones against a private Asterisk and against the Kamailio/PyHSS lab.
//
// It is test-only and never part of a product binary. It builds only with the tag xphone_spike and a separate
// module file (scripts/test-xphone-spike.sh writes one), so the root go.mod does not change.
//
// The tone and capture checks in markers.go and pcap.go do not import xphone: they decode the captured RTP with
// voice/rtp, so a marker that xphone reports as heard is checked again from the wire.
package xphonespike
