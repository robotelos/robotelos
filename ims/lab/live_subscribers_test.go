//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"time"
)

// subscriber is a person of the lab with a phone.
type subscriber struct {
	profile
	imsi, number string
	port         int    // of the phone
	route        string // the Service-Route of the registration, which the calls of this phone use
}

// newSubscriber gives the subscriber at this place of the list its numbers and the port of its phone.
func newSubscriber(p profile, plmn string, place int) subscriber {
	return subscriber{
		profile: p, imsi: fmt.Sprintf("%s%0*d", plmn, 15-len(plmn), place+1), number: fmt.Sprintf("555010%d", place+1), port: 5092 + place,
	}
}

// prepare adds the subscribers to a fresh lab, checks the filter rules that the core will get, and registers the phones.
func (l *liveLab) prepare(ctx context.Context) error {
	list, err := l.pyhss(ctx, http.MethodGet, "/ims_subscriber/list", nil)
	if err != nil {
		return err
	}
	if err := checkFresh(list); err != nil {
		return err
	}
	written := make(map[string]string)
	for _, p := range profiles {
		if written[p.name], err = l.addSubscriber(ctx, l.subscribers[p.name]); err != nil {
			return fmt.Errorf("add the subscriber %s: %w", p.name, err)
		}
	}
	if err := l.checkProfiles(ctx, written); err != nil {
		return err
	}
	for _, p := range profiles {
		person := l.subscribers[p.name]
		if person.route, err = l.register(ctx, person); err != nil {
			return fmt.Errorf("register the phone of %s: %w", p.name, err)
		}
		l.subscribers[p.name] = person
	}
	fmt.Println(len(profiles), "phones are registered, and the core gets their filter rules")
	return nil
}

func profileFile(name string) string { return "ifc/" + name + ".xml" }

// addSubscriber writes the profile for PyHSS, which reads the same volume below its own directory, and returns its text.
func (l *liveLab) addSubscriber(ctx context.Context, s subscriber) (string, error) {
	text, err := userDataXML(l.domain, s.imsi, s.number, s.rules)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile("/pyhss/"+profileFile(s.name), []byte(text), 0o644); err != nil {
		return "", fmt.Errorf("write the profile: %w", err)
	}
	_, err = l.pyhss(ctx, http.MethodPut, "/ims_subscriber/", map[string]any{
		"imsi": s.imsi, "msisdn": s.number, "ifc_path": profileFile(s.name),
	})
	return text, err
}

// checkProfiles asks the subscriber database for every profile, as the core does over the Cx interface. The script has the
// Diameter codec of PyHSS, and it checks both sides against the XML schema of the interface.
func (l *liveLab) checkProfiles(ctx context.Context, written map[string]string) error {
	arguments := []string{"-B", "/opt/robotelos-tests/robotelos_ims_lab_cx.py", "/opt/ims-lab/CxDataType_Rel7.xsd", l.domain}
	for _, p := range profiles {
		arguments = append(arguments, l.subscribers[p.name].imsi+"=/pyhss/"+profileFile(p.name))
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", arguments...)
	cmd.Dir = "/pyhss/services" // the codec opens ../config.yaml
	log, err := os.Create(l.file("cx.log"))
	if err != nil {
		return fmt.Errorf("create the log of the Cx check: %w", err)
	}
	defer func() { _ = log.Close() }()
	cmd.Stderr = log
	answer, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("ask for the profiles over Cx: %w, see %s", err, log.Name())
	}
	var returned map[string]string // by IMSI
	if err := json.Unmarshal(answer, &returned); err != nil {
		return fmt.Errorf("read the profiles from Cx: %w", err)
	}
	for _, p := range profiles {
		if err := checkUserData(returned[l.subscribers[p.name].imsi], written[p.name]); err != nil {
			return fmt.Errorf("the profile of %s: %w", p.name, err)
		}
	}
	return nil
}

// newID stores something in PyHSS and returns its number.
func (l *liveLab) newID(ctx context.Context, path, name string, body map[string]any) (int, error) {
	answer, err := l.pyhss(ctx, http.MethodPut, path, body)
	if err != nil {
		return 0, err
	}
	var stored map[string]any
	if err := json.Unmarshal(answer, &stored); err != nil {
		return 0, fmt.Errorf("read the answer of %s: %w", path, err)
	}
	id, ok := stored[name].(float64)
	if !ok {
		return 0, fmt.Errorf("the answer of %s has no %s", path, name)
	}
	return int(id), nil
}

// pyhss calls the API of the subscriber database.
func (l *liveLab) pyhss(ctx context.Context, method, path string, body map[string]any) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return nil, fmt.Errorf("write the request for %s: %w", path, err)
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://"+l.pyhssIP+":8080"+path, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("make the request for %s: %w", path, err)
	}
	request.Header.Set("Content-Type", "application/json")
	answer, err := send(request)
	return []byte(answer), err
}
