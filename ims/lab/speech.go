// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// speechDirectory is where the services of deploy/ims-lab/compose.speech.yaml find their files.
const speechDirectory = "/speech"

// spokenCall is what those services must know: the two phones, the room on Asterisk and the Application Server.
type spokenCall struct {
	domain, runnerIP, pcscfIP string
	run                       string     // the directory of this run
	user, other, room         subscriber // all three are registered
	serverSettings            []string
	password                  string // of the interface through which the phones use Asterisk
}

// String leaves the password out.
func (c spokenCall) String() string { return "the spoken call of " + c.run }

// GoString leaves the password out.
func (c spokenCall) GoString() string { return c.String() }

// write writes the files so that only the owner reads them. It replaces those of an earlier lab.
func (c spokenCall) write(directory string) error {
	files, err := c.files()
	if err != nil {
		return err
	}
	for name, text := range files {
		file := filepath.Join(directory, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return fmt.Errorf("create the directory of %s: %w", file, err)
		}
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) { // an old file would keep its mode
			return fmt.Errorf("remove the old file: %w", err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			return fmt.Errorf("write a file of the spoken call: %w", err)
		}
	}
	return nil
}

// files returns the text of each file by its name.
func (c spokenCall) files() (map[string]string, error) {
	if err := c.check(); err != nil {
		return nil, err
	}
	return map[string]string{
		"phones.json": c.phones(),
		"phone.env": shellLines(
			"ROBOTELOS_PHONE_FILE="+speechDirectory+"/phones.json",
			"ROBOTELOS_PHONE_ARI=http://127.0.0.1:8088/ari",
			"ROBOTELOS_PHONE_ARI_USER=phone-lab",
			"ROBOTELOS_PHONE_ARI_PASSWORD="+c.password,
			"ROBOTELOS_PHONE_RECORDINGS="+c.run+"/recordings",
		),
		"ims-as.env":               shellLines(c.serverSettings...),
		"asterisk/http.conf":       httpConf,
		"asterisk/ari.conf":        ariConf + "password = " + c.password + "\n",
		"asterisk/pjsip.conf":      c.pjsipConf(),
		"asterisk/extensions.conf": extensionsConf,
	}, nil
}

// phones is the file of voice/cmd/phone-caller. After check no value needs an escape in JSON.
func (c spokenCall) phones() string {
	phone := func(s subscriber) string {
		return fmt.Sprintf(`{"identity": "sip:%s@%s", "address": "%s:%d", "route": %q}`, s.imsi, c.domain, c.runnerIP, s.port, s.route)
	}
	return fmt.Sprintf(`{"proxy": "%s:5060", "room": "sip:%s@%s", "user": %s, "other": %s}`,
		c.pcscfIP, c.room.imsi, c.domain, phone(c.user), phone(c.other))
}

const httpConf = `[general]
enabled = yes
bindaddr = 127.0.0.1
bindport = 8088
`

const ariConf = `[general]
enabled = yes
[phone-lab]
type = user
read_only = no
`

// pjsipConf lets only the P-CSCF call the room. The P-CSCF sends large requests over TCP.
func (c spokenCall) pjsipConf() string {
	room := fmt.Sprintf("%s:%d", c.runnerIP, c.room.port)
	return `[udp]
type = transport
protocol = udp
bind = ` + room + `
[tcp]
type = transport
protocol = tcp
bind = ` + room + `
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
match = ` + c.pcscfIP + "\n"
}

// voice/cmd/phone-caller waits for the callers in this Stasis application.
const extensionsConf = `[robotelos-lab]
exten => _X.,1,Answer()
same => n,Stasis(robotelos-lab)
same => n,Hangup()
`

var needsNoQuotes = regexp.MustCompile(`^[A-Za-z0-9@%+=:,./_-]+$`)

// quoted is the value as one word of a shell. A safe value stays as it is, because the workflow reads the password with sed.
func quoted(value string) string {
	if needsNoQuotes.MatchString(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func shellLines(settings ...string) string {
	var lines strings.Builder
	for _, setting := range settings {
		name, value, _ := strings.Cut(setting, "=")
		lines.WriteString(name + "=" + quoted(value) + "\n")
	}
	return lines.String()
}

var (
	domainName    = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)
	directoryName = regexp.MustCompile(`^/[^\x00-\x1f\x7f]+$`)
	settingLine   = regexp.MustCompile(`^[A-Z][A-Z0-9_]*=[^\x00-\x1f\x7f]*$`)
	imsiDigits    = regexp.MustCompile(`^\d{15}$`)
	routeEntry    = regexp.MustCompile(`^<sip:[^\x00-\x20\x7f-\x{10ffff}"\\]+>$`) // printable ASCII without a space, a quote and a backslash
	passwordHex   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// check refuses a value that could add a line or a setting to a file.
func (c spokenCall) check() error {
	problems := []error{
		checkAddress("the address of the runner", c.runnerIP),
		checkAddress("the address of the P-CSCF", c.pcscfIP),
		checkText("the domain", c.domain, domainName),
		checkText("the directory of the run", c.run, directoryName),
		checkSubscriber("user", c.user), checkSubscriber("other", c.other), checkSubscriber("the room", c.room),
	}
	for _, setting := range c.serverSettings {
		problems = append(problems, checkText("a setting of the server", setting, settingLine))
	}
	if !passwordHex.MatchString(c.password) {
		problems = append(problems, errors.New("the password of the room is not 64 hexadecimal digits"))
	}
	return errors.Join(problems...)
}

func checkSubscriber(name string, s subscriber) error {
	var portProblem error
	if s.port < 1 || s.port > 65535 {
		portProblem = fmt.Errorf("the port of %s has an unexpected value: %d", name, s.port)
	}
	return errors.Join(checkText("the IMSI of "+name, s.imsi, imsiDigits), portProblem, checkText("the route of "+name, s.route, routeEntry))
}

func checkText(name, value string, allowed *regexp.Regexp) error {
	if !allowed.MatchString(value) {
		return fmt.Errorf("%s has an unexpected value: %q", name, value)
	}
	return nil
}

func checkAddress(name, value string) error {
	if address, err := netip.ParseAddr(value); err != nil || !address.Is4() {
		return fmt.Errorf("%s is not an IPv4 address: %q", name, value)
	}
	return nil
}
