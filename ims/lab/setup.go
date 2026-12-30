// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
)

// healthAddress is where the server shows that it is ready, and its counters.
const healthAddress = "127.0.0.1:8091"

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

// serverSettings is the environment of the Application Server. It listens on the address that the filter rules name. Under
// another host than theirs it refuses every call.
func serverSettings(host, runnerIP, scscfIP, domain string) []string {
	return []string{
		"ROBOTELOS_IMS_AS_LISTEN=" + net.JoinHostPort(runnerIP, serverPort),
		"ROBOTELOS_IMS_AS_HOST=" + host,
		"ROBOTELOS_IMS_AS_PEERS=scscf." + domain + "=" + scscfIP + ":6060",
		"ROBOTELOS_IMS_AS_INSECURE_UDP=true",
		"ROBOTELOS_IMS_AS_HEALTH_LISTEN=" + healthAddress,
		"ROBOTELOS_IMS_AS_DRAIN=0s",
	}
}

// checkFresh refuses a lab that another run has used. list is what the subscriber database answers for all subscribers.
func checkFresh(list []byte) error {
	var subscribers []json.RawMessage
	if err := json.Unmarshal(list, &subscribers); err != nil {
		return fmt.Errorf("the subscriber database did not list its subscribers: %w", err)
	}
	if subscribers == nil {
		return errors.New("the subscriber database did not list its subscribers")
	}
	if len(subscribers) > 0 {
		return fmt.Errorf("this lab has %d subscribers already, and every run needs a fresh lab. Remove it with "+
			"'docker compose -f deploy/ims-lab/compose.yaml down --volumes' and start it again. A lab for spoken calls also "+
			"needs '-f deploy/ims-lab/compose.speech.yaml' in this command", len(subscribers))
	}
	return nil
}
