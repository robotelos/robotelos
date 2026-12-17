//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"time"
)

// The public test set 1 of Milenage. These keys belong to a lab that is thrown away.
const (
	simKey          = "465b5ce8b199b49faa5f0a2ee238a6bc"
	operatorKey     = "cdc202d5123e20f62b6d676ac72cb318"
	operatorVariant = "cd63cb71954a9f4e48a5994e37a02baf"
)

// addSIM gives the subscriber the keys with which the phone answers the challenge of the core.
func (l *liveLab) addSIM(ctx context.Context, s subscriber) error {
	apn, err := l.newID(ctx, "/apn/", "apn_id", map[string]any{
		"apn": "robotelos-ims-lab", "apn_ambr_dl": 1000000, "apn_ambr_ul": 1000000,
	})
	if err != nil {
		return err
	}
	keys, err := l.newID(ctx, "/auc/", "auc_id", map[string]any{
		"imsi": s.imsi, "ki": simKey, "opc": operatorVariant, "amf": "8000", "sqn": 0,
	})
	if err != nil {
		return err
	}
	_, err = l.pyhss(ctx, http.MethodPut, "/subscriber/", map[string]any{
		"imsi": s.imsi, "msisdn": s.number, "enabled": true, "auc_id": keys, "default_apn": apn, "apn_list": strconv.Itoa(apn),
	})
	return err
}

var serviceRoute = regexp.MustCompile(`(?im)^Service-Route:\s*([^\r\n]+)`)

// entry is the server of the core to which a phone sends its registration.
type entry struct{ address, visitedNetwork string }

// throughPCSCF is the way of every phone. The P-CSCF adds the visited network itself.
func (l *liveLab) throughPCSCF() entry { return entry{address: l.pcscf()} }

// throughICSCF leaves the P-CSCF out, so the phone names the visited network.
func (l *liveLab) throughICSCF() entry {
	return entry{net.JoinHostPort(l.icscfIP, "4060"), "\r\nP-Visited-Network-ID: \"" + l.domain + "\""}
}

// register registers the phone and returns its Service-Route. SIPp answers the challenge of the core (AKAv1-MD5) and needs
// a 200.
func (l *liveLab) register(ctx context.Context, s subscriber, through entry) (string, error) {
	if err := l.addSIM(ctx, s); err != nil {
		return "", err
	}
	values := l.file("register-" + s.name + "-values.csv")
	login := fmt.Sprintf("[authentication username=%s@%s aka_K=0x%s aka_OP=0x%s]", s.imsi, l.domain, simKey, operatorKey)
	if err := os.WriteFile(values, []byte("SEQUENTIAL\n"+s.imsi+";"+l.domain+";"+login+"\n"), 0o644); err != nil {
		return "", fmt.Errorf("write the values for SIPp: %w", err)
	}
	// Nobody registers again, so it asks for an hour. The core grants 3240 s, more than a run takes.
	phone, err := l.startPhone(ctx, "register-"+s.name, "/opt/robotelos-tests/test-ims-register.xml", s.port,
		"-inf", values, "-key", "lab_expires", "3600", "-key", "lab_visited_header", through.visitedNetwork, through.address)
	if err != nil {
		return "", err
	}
	defer phone.kill()
	if err := phone.wait(55 * time.Second); err != nil {
		messages, traceErr := phone.messages()
		return "", errors.Join(fmt.Errorf("%w, and the phone received %s", err, receivedNames(messages)), traceErr)
	}
	if err := l.checkServingCSCF(ctx, s.imsi); err != nil {
		return "", err
	}
	trace, err := os.ReadFile(phone.trace)
	if err != nil {
		return "", fmt.Errorf("read the trace of the registration: %w", err)
	}
	routes := serviceRoute.FindAllStringSubmatch(string(trace), -1)
	if routes == nil {
		return "", fmt.Errorf("the phone received no Service-Route, see %s", phone.trace)
	}
	return routes[len(routes)-1][1], nil
}

// checkServingCSCF checks that the subscriber database knows which S-CSCF serves the phone.
func (l *liveLab) checkServingCSCF(ctx context.Context, imsi string) error {
	answer, err := l.pyhss(ctx, http.MethodGet, "/ims_subscriber/ims_subscriber_imsi/"+imsi, nil)
	if err != nil {
		return err
	}
	var stored struct {
		SCSCF string `json:"scscf"`
		Since string `json:"scscf_timestamp"`
	}
	if err := json.Unmarshal(answer, &stored); err != nil {
		return fmt.Errorf("read the subscriber: %w", err)
	}
	if want := "sip:scscf." + l.domain + ":6060"; stored.SCSCF != want || stored.Since == "" {
		return fmt.Errorf("the subscriber database has the S-CSCF %q since %q, expected %q", stored.SCSCF, stored.Since, want)
	}
	return nil
}
