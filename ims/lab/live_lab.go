//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// liveLab knows the addresses of the running lab, its subscribers and the directory of this run. The tests use it, and the
// program that prepares the spoken call.
type liveLab struct {
	directory, domain                            string
	runnerIP, pyhssIP, pcscfIP, icscfIP, scscfIP string
	plmn                                         string // the start of every IMSI
	profiles                                     []profile
	subscribers                                  map[string]subscriber
}

// openLab reads the settings of the container and gives every profile a subscriber.
func openLab(profiles []profile) (*liveLab, error) {
	l := &liveLab{profiles: profiles, subscribers: make(map[string]subscriber)}
	var mcc, mnc string
	for name, value := range map[string]*string{
		"IMS_LAB_RUN": &l.directory, "RUNNER_IP": &l.runnerIP, "PYHSS_IP": &l.pyhssIP, "PCSCF_IP": &l.pcscfIP,
		"ICSCF_IP": &l.icscfIP, "SCSCF_IP": &l.scscfIP, "MCC": &mcc, "MNC": &mnc,
	} {
		if *value = os.Getenv(name); *value == "" {
			return nil, errors.New(name + " is not set: this program runs in the lab, with 'ims-lab-test' (deploy/ims-lab/README.md)")
		}
	}
	l.plmn = mcc + mnc
	l.domain = "ims.mnc" + strings.Repeat("0", max(0, 3-len(mnc))) + mnc + ".mcc" + mcc + ".3gppnetwork.org"
	for i, p := range profiles {
		l.subscribers[p.name] = newSubscriber(p, l.plmn, i)
	}
	return l, nil
}

func (l *liveLab) file(name string) string { return filepath.Join(l.directory, name) }

// pcscf is the address of the core for the phones.
func (l *liveLab) pcscf() string { return net.JoinHostPort(l.pcscfIP, "5060") }

func randomHex(bytes int) string {
	random := make([]byte, bytes)
	_, _ = rand.Read(random) // it never fails
	return hex.EncodeToString(random)
}
