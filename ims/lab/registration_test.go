//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import "testing"

// Every call uses phones that registered through the P-CSCF. This is one more phone, and it registers at the I-CSCF. It is
// a new subscriber, so the subscriber database learns the S-CSCF from this registration.
func TestRegistrationThroughTheICSCF(t *testing.T) {
	live.usedBy(t.Name())
	phone := newSubscriber(profile{name: "through-icscf"}, live.plmn, len(live.profiles))
	written, err := live.addSubscriber(t.Context(), phone)
	if err != nil {
		t.Fatal(err)
	}
	if err := live.checkProfiles(t.Context(), map[string]string{phone.name: written}, phone); err != nil {
		t.Fatal(err)
	}
	if _, err := live.register(t.Context(), phone, live.throughICSCF()); err != nil {
		t.Fatal(err)
	}
}
