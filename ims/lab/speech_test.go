// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	testPassword = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testRoute    = "<sip:orig@scscf.ims.mnc001.mcc001.3gppnetwork.org:6060;lr>"
)

// testSpokenCall is a call after the registration of the two phones and the room.
func testSpokenCall() spokenCall {
	const domain = "ims.mnc001.mcc001.3gppnetwork.org"
	return spokenCall{
		domain: domain, runnerIP: "172.22.0.22", pcscfIP: "172.22.0.21", run: "/results/20261217T120000Z-speech",
		user:           subscriber{imsi: "001010000000001", port: 5092, route: testRoute},
		other:          subscriber{imsi: "001010000000002", port: 5093, route: testRoute},
		room:           subscriber{imsi: "001010000000003", port: 5094, route: testRoute},
		serverSettings: serverSettings(serverHost, "172.22.0.22", "172.22.0.20", domain),
		password:       testPassword,
	}
}

func filesOf(t *testing.T, c spokenCall) map[string]string {
	t.Helper()
	files, err := c.files()
	noError(t, err)
	return files
}

func TestTheFilesOfTheSpokenCall(t *testing.T) {
	files := filesOf(t, testSpokenCall())
	tests := []struct{ name, file, want string }{
		{"the phones know their address, their route and the room", "phones.json", `{"proxy": "172.22.0.21:5060", "room": "sip:001010000000003@ims.mnc001.mcc001.3gppnetwork.org", "user": {"identity": "sip:001010000000001@ims.mnc001.mcc001.3gppnetwork.org", "address": "172.22.0.22:5092", "route": "<sip:orig@scscf.ims.mnc001.mcc001.3gppnetwork.org:6060;lr>"}, "other": {"identity": "sip:001010000000002@ims.mnc001.mcc001.3gppnetwork.org", "address": "172.22.0.22:5093", "route": "<sip:orig@scscf.ims.mnc001.mcc001.3gppnetwork.org:6060;lr>"}}`},
		{"the phones get the room and the directory of the run", "phone.env", `ROBOTELOS_PHONE_FILE=/speech/phones.json
ROBOTELOS_PHONE_ARI=http://127.0.0.1:8088/ari
ROBOTELOS_PHONE_ARI_USER=phone-lab
ROBOTELOS_PHONE_ARI_PASSWORD=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
ROBOTELOS_PHONE_RECORDINGS=/results/20261217T120000Z-speech/recordings
`},
		{"the server gets its settings", "ims-as.env", `ROBOTELOS_IMS_AS_LISTEN=172.22.0.22:5090
ROBOTELOS_IMS_AS_HOST=robotelos-ims-as
ROBOTELOS_IMS_AS_PEERS=scscf.ims.mnc001.mcc001.3gppnetwork.org=172.22.0.20:6060
ROBOTELOS_IMS_AS_INSECURE_UDP=true
ROBOTELOS_IMS_AS_HEALTH_LISTEN=127.0.0.1:8091
ROBOTELOS_IMS_AS_DRAIN=0s
`},
		{"the interface of Asterisk is local", "asterisk/http.conf", `[general]
enabled = yes
bindaddr = 127.0.0.1
bindport = 8088
`},
		{"the interface of Asterisk has the password", "asterisk/ari.conf", `[general]
enabled = yes
[phone-lab]
type = user
read_only = no
password = 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
`},
		{"only the P-CSCF may call the room", "asterisk/pjsip.conf", `[udp]
type = transport
protocol = udp
bind = 172.22.0.22:5094
[tcp]
type = transport
protocol = tcp
bind = 172.22.0.22:5094
[core]
type = endpoint
context = robotelos-lab
disallow = all
allow = ulaw
rtcp_mux = yes
direct_media = no
timers = no
[core-identify]
type = identify
endpoint = core
match = 172.22.0.21
`},
		{"everybody who calls enters the application of the phones", "asterisk/extensions.conf", `[robotelos-lab]
exten => _X.,1,Answer()
same => n,Stasis(robotelos-lab)
same => n,Hangup()
`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if files[test.file] != test.want {
				t.Errorf("%s:\n%s\nwant:\n%s", test.file, files[test.file], test.want)
			}
		})
	}
	if len(files) != len(tests) {
		t.Errorf("%d files, want %d", len(files), len(tests))
	}
}

func TestValuesAreQuotedForTheShell(t *testing.T) {
	for value, want := range map[string]string{
		"a@%+=:,./-_Z9":          "a@%+=:,./-_Z9",
		"":                       "''",
		"a b;$(touch x)'\"`y`":   `'a b;$(touch x)'"'"'"` + "`y`'",
		"ends with a new line\n": "'ends with a new line\n'",
	} {
		if found := quoted(value); found != want {
			t.Errorf("%q became %s, want %s", value, found, want)
		}
	}
	c := testSpokenCall()
	c.run, c.serverSettings = "/results/a b", []string{"ROBOTELOS_IMS_AS_HOST=$(touch x)"}
	files := filesOf(t, c)
	if text := files["ims-as.env"]; text != "ROBOTELOS_IMS_AS_HOST='$(touch x)'\n" {
		t.Errorf("the settings of the server: %s", text)
	}
	if text := files["phone.env"]; !strings.Contains(text, "RECORDINGS='/results/a b/recordings'\n") {
		t.Errorf("the settings of the phones: %s", text)
	}
}

func TestOnlyTwoFilesHaveThePassword(t *testing.T) {
	for name, text := range filesOf(t, testSpokenCall()) {
		want := name == "phone.env" || name == "asterisk/ari.conf"
		if found := strings.Contains(text, testPassword); found != want {
			t.Errorf("%s has the password: %v, want %v", name, found, want)
		}
	}
}

// A value must not add a line or a setting to a file.
func TestAWrongValueOfTheSpokenCallIsRefused(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*spokenCall)
		want   string
	}{
		"a line after the address": {func(c *spokenCall) { c.runnerIP = "172.22.0.22\nmatch = 0.0.0.0/0" }, "the address of the runner"},
		"a network":                {func(c *spokenCall) { c.pcscfIP = "0.0.0.0/0" }, "the address of the P-CSCF"},
		"an IPv6 address":          {func(c *spokenCall) { c.pcscfIP = "::1" }, "the address of the P-CSCF"},
		"a space in the domain":    {func(c *spokenCall) { c.domain = "ims lab" }, "the domain"},
		"a relative directory":     {func(c *spokenCall) { c.run = "results/x" }, "the directory of the run"},
		"a line in the directory":  {func(c *spokenCall) { c.run = "/results/x\ny" }, "the directory of the run"},
		"a line in a setting":      {func(c *spokenCall) { c.serverSettings = []string{"HOST=a\nb"} }, "a setting of the server"},
		"no name of a setting":     {func(c *spokenCall) { c.serverSettings = []string{"A B=x"} }, "a setting of the server"},
		"an unknown person":        {func(c *spokenCall) { c.room = subscriber{} }, "the IMSI of the room"},
		"no IMSI":                  {func(c *spokenCall) { c.other.imsi = "1@x" }, "the IMSI of other"},
		"no port":                  {func(c *spokenCall) { c.other.port = 0 }, "the port of other"},
		"a port that is too high":  {func(c *spokenCall) { c.other.port = 65536 }, "the port of other"},
		"no route":                 {func(c *spokenCall) { c.other.route = "" }, "the route of other"},
		"a line after the route":   {func(c *spokenCall) { c.other.route += "\r\nX: y" }, "the route of other"},
		"a route without brackets": {func(c *spokenCall) { c.other.route = "sip:orig@scscf" }, "the route of other"},
		"a quote in the route":     {func(c *spokenCall) { c.other.route = `<sip:a", "x": "b>` }, "the route of other"},
		"a letter outside ASCII":   {func(c *spokenCall) { c.other.route = "<sip:m\u00fcller@scscf>" }, "the route of other"},
	} {
		t.Run(name, func(t *testing.T) {
			c := testSpokenCall()
			test.change(&c)
			_, err := c.files()
			if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), testPassword) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestAWrongPasswordIsRefusedAndNotShown(t *testing.T) {
	for _, wrong := range []string{"", "short", testPassword + "\n", strings.ReplaceAll(testPassword, "0", "]")} {
		c := testSpokenCall()
		c.password = wrong
		if _, err := c.files(); err == nil || err.Error() != "the password of the room is not 64 hexadecimal digits" {
			t.Errorf("error = %v", err)
		}
	}
}

func TestTheTextOfTheSpokenCallDoesNotHaveThePassword(t *testing.T) {
	c := testSpokenCall()
	if text := fmt.Sprintf("%v %+v %#v", c, c, c); strings.Contains(text, testPassword) {
		t.Error(text)
	}
}

func TestOnlyTheOwnerReadsTheFilesAndOldOnesAreReplaced(t *testing.T) {
	directory := t.TempDir()
	noError(t, os.WriteFile(filepath.Join(directory, "phone.env"), []byte(strings.Repeat("x", 5000)), 0o644)) //nolint:gosec // the old file is open to all
	c := testSpokenCall()
	noError(t, c.write(directory))
	for name, want := range filesOf(t, c) {
		file := filepath.Join(directory, name)
		text, err := os.ReadFile(file)
		noError(t, err)
		if string(text) != want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, text, want)
		}
		info, err := os.Stat(file)
		noError(t, err)
		if mode := info.Mode().Perm(); mode != 0o600 && runtime.GOOS != "windows" {
			t.Errorf("%s has the mode %o", name, mode)
		}
	}
}
