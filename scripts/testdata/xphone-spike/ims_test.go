// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build xphone_spike

package xphonespike

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	xphone "github.com/x-phone/xphone-go"
)

// imsPhone builds a phone for the IMS lab and keeps every SIP message it observes in file.
func imsPhone(t *testing.T, file string, opts ...xphone.PhoneOption) (xphone.Phone, func() []xphone.SIPMessage) {
	t.Helper()
	log, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	var mu sync.Mutex
	var seen []xphone.SIPMessage
	observer := func(m xphone.SIPMessage) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, m)
		_ = json.NewEncoder(log).Encode(m)
	}
	phone := xphone.New(append(opts, xphone.WithSIPObserver(observer))...)
	return phone, func() []xphone.SIPMessage {
		mu.Lock()
		defer mu.Unlock()
		return append([]xphone.SIPMessage(nil), seen...)
	}
}

func imsEnv(t *testing.T, names ...string) map[string]string {
	t.Helper()
	values := map[string]string{}
	for _, n := range names {
		values[n] = os.Getenv(n)
		if values[n] == "" {
			t.Skipf("%s is not set; scripts/test-xphone-spike.sh ims sets it", n)
		}
	}
	return values
}

// TestIMSRegisterAKA sends one xphone REGISTER through the P-CSCF for a synthetic subscriber. xphone has no AKA:
// the test records what the core asked for and how xphone answered. It never fakes a successful authentication.
func TestIMSRegisterAKA(t *testing.T) {
	env := imsEnv(t, "XPHONE_IMS_PCSCF", "XPHONE_IMS_DOMAIN", "XPHONE_IMS_IMSI", "XPHONE_SPIKE_OUT")
	domain, imsi := env["XPHONE_IMS_DOMAIN"], env["XPHONE_IMS_IMSI"]
	phone, seen := imsPhone(t, filepath.Join(env["XPHONE_SPIKE_OUT"], "ims-register-xphone.jsonl"),
		// The password is no AKA response; xphone has no place to compute one (see the evaluation document).
		xphone.WithCredentials(imsi, "not-an-aka-response", domain),
		xphone.WithAuthUsername(imsi+"@"+domain),
		xphone.WithOutboundProxy("sip:"+env["XPHONE_IMS_PCSCF"]),
		xphone.WithNAT(),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := phone.Connect(ctx)
	t.Logf("xphone Connect: %v (state %v)", err, phone.State())
	var challenge string
	for _, m := range seen() {
		t.Logf("%s %s %d %s CSeq=%s", m.Direction, m.Method, m.StatusCode, m.Reason, m.CSeq)
		if m.IsResponse && m.StatusCode == 401 {
			challenge = m.Headers["Www-Authenticate"]
		}
	}
	if err == nil {
		_ = phone.Disconnect()
		t.Fatal("xphone registered: that contradicts the reading that it cannot answer AKAv1-MD5; inspect the trace")
	}
	if challenge == "" {
		t.Fatal("no 401 challenge observed: the core did not get as far as authentication")
	}
	// SIPp hints AKAv1-MD5 with an empty Authorization header in its first REGISTER; xphone sends none and has no
	// option for one, so the core may choose another algorithm. Either way xphone cannot answer AKA.
	t.Logf("RESULT: challenge %q (AKAv1-MD5: %v); xphone did not register: %v", challenge,
		strings.Contains(strings.ToUpper(challenge), "AKAV1-MD5"), err)
}

// TestIMSCallServiceRoute places one call from xphone through the P-CSCF with the Service-Route that SIPp received
// when it registered the line from the same container address.
func TestIMSCallServiceRoute(t *testing.T) {
	env := imsEnv(t, "XPHONE_IMS_PCSCF", "XPHONE_IMS_DOMAIN", "XPHONE_IMS_IMSI", "XPHONE_IMS_SERVICE_ROUTE", "XPHONE_IMS_CALLEE", "XPHONE_SPIKE_OUT")
	domain := env["XPHONE_IMS_DOMAIN"]
	variants := []struct {
		name string
		opts []xphone.PhoneOption
		dial []xphone.DialOption
	}{
		{"outbound_proxy_and_route_header",
			[]xphone.PhoneOption{xphone.WithOutboundProxy("sip:" + env["XPHONE_IMS_PCSCF"])},
			[]xphone.DialOption{xphone.WithHeader("Route", env["XPHONE_IMS_SERVICE_ROUTE"])}},
		{"one_route_header_with_both",
			nil,
			[]xphone.DialOption{xphone.WithHeader("Route", "<sip:"+env["XPHONE_IMS_PCSCF"]+";lr>, "+env["XPHONE_IMS_SERVICE_ROUTE"])}},
	}
	for _, v := range variants {
		t.Run(v.name, func(t *testing.T) {
			opts := append([]xphone.PhoneOption{
				xphone.WithCredentials(env["XPHONE_IMS_IMSI"], "unused", domain),
				xphone.WithRegistrarless(),
				xphone.WithCodecs(xphone.CodecPCMU),
			}, v.opts...)
			phone, seen := imsPhone(t, filepath.Join(env["XPHONE_SPIKE_OUT"], "ims-call-"+v.name+".jsonl"), opts...)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := phone.Prepare(ctx); err != nil {
				t.Fatalf("prepare: %v", err)
			}
			defer func() { _ = phone.Disconnect() }()
			call, err := phone.Dial(ctx, "sip:"+env["XPHONE_IMS_CALLEE"]+"@"+domain, append(v.dial, xphone.WithDialTimeout(12*time.Second))...)
			for _, m := range seen() {
				t.Logf("%s %s %d %s Route=%q", m.Direction, m.Method, m.StatusCode, m.Reason, m.Headers["Route"])
			}
			if err != nil {
				t.Logf("RESULT %s: the call failed: %v", v.name, err)
				return
			}
			t.Logf("RESULT %s: the call was answered", v.name)
			_ = call.End()
		})
	}
}
