// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"encoding/xml"
	"fmt"
	"strconv"
)

// The service after ours in the chain. deploy/ims-lab/downstream.cfg has the same name and port.
const (
	nextServiceHost = "robotelos-ims-downstream"
	nextServicePort = "5091"
	nextServiceURI  = "sip:" + nextServiceHost + ":" + nextServicePort
)

// rule is one filter rule of a subscriber. It tells the core which server to ask about a call.
type rule struct {
	side     string // originating: calls by the subscriber, terminating: calls to it
	server   string
	priority int  // the lower number is asked first, and no number occurs twice in a profile (3GPP TS 29.228, B.2.2)
	endsCall bool // when the server fails, the call ends instead of going on without it
}

type profile struct {
	name  string
	rules []rule
}

// profiles are the subscribers of the lab.
var profiles = []profile{
	{name: "originating", rules: []rule{{side: originating, server: serverURI}}},
	{name: "terminating", rules: []rule{{side: terminating, server: serverURI}}},
	{name: "bypass"},
	{name: "ending", rules: []rule{{side: terminating, server: serverURI, endsCall: true}}},
	// The next service stands first, so only the priority says that our server is asked first.
	{name: "chained", rules: []rule{
		{side: originating, server: nextServiceURI, priority: 1},
		{side: originating, server: serverURI, priority: 0},
		{side: terminating, server: nextServiceURI, priority: 3},
		{side: terminating, server: serverURI, priority: 2},
	}},
	// The core must not ask our server about a call by this subscriber, although a rule names it.
	{name: "downstream-only", rules: []rule{
		{side: originating, server: nextServiceURI, priority: 0},
		{side: terminating, server: serverURI, priority: 1},
	}},
}

// speechProfiles are the two people of the spoken call and the room that both call. The core asks our server about the calls
// of both people.
var speechProfiles = []profile{
	{name: "user", rules: []rule{{side: originating, server: serverURI}}},
	{name: "other", rules: []rule{{side: originating, server: serverURI}}},
	{name: "room"},
}

// userData is the profile in the form of the Cx interface, as the subscriber database sends it to the core.
type userData struct {
	XMLName   xml.Name         `xml:"IMSSubscription"`
	PrivateID string           `xml:"PrivateID"`
	Profiles  []serviceProfile `xml:"ServiceProfile"`
}

type serviceProfile struct {
	Identities []identity  `xml:"PublicIdentity"`
	Criteria   []criterion `xml:"InitialFilterCriteria"`
}

type identity struct {
	Barring string `xml:"BarringIndication"`
	URI     string `xml:"Identity"`
}

type criterion struct {
	Priority        string    `xml:"Priority"`
	AllConditions   string    `xml:"TriggerPoint>ConditionTypeCNF"`
	Triggers        []trigger `xml:"TriggerPoint>SPT"`
	Server          string    `xml:"ApplicationServer>ServerName"`
	DefaultHandling string    `xml:"ApplicationServer>DefaultHandling"`
}

type trigger struct {
	Negated     string `xml:"ConditionNegated"`
	Group       string `xml:"Group"`
	Method      string `xml:"Method,omitempty"`
	SessionCase string `xml:"SessionCase,omitempty"`
}

// userDataXML writes the profile of one subscriber.
func userDataXML(domain, imsi, number string, rules []rule) (string, error) {
	data := serviceProfile{Identities: []identity{{"0", "sip:" + imsi + "@" + domain}, {"0", "sip:" + number + "@" + domain}}}
	for _, r := range rules {
		data.Criteria = append(data.Criteria, r.criterion())
	}
	return encode(userData{PrivateID: imsi + "@" + domain, Profiles: []serviceProfile{data}})
}

// criterion says: when an INVITE comes for this side, ask this server.
func (r rule) criterion() criterion {
	sessionCase, handling := "0", "0"
	if r.side == terminating {
		sessionCase = "1" // calls to a subscriber who is registered
	}
	if r.endsCall {
		handling = "1"
	}
	return criterion{
		Priority: strconv.Itoa(r.priority), AllConditions: "1", Server: r.server, DefaultHandling: handling,
		Triggers: []trigger{{Negated: "0", Group: "0", Method: "INVITE"}, {Negated: "0", Group: "1", SessionCase: sessionCase}},
	}
}

func encode(data userData) (string, error) {
	text, err := xml.MarshalIndent(data, "", "  ")
	if err != nil {
		return "", fmt.Errorf("write a subscriber profile: %w", err)
	}
	return xml.Header + string(text) + "\n", nil
}

// checkUserData compares the profile that the subscriber database returns with the one that was written.
func checkUserData(returned, written string) error {
	var data userData
	if err := xml.Unmarshal([]byte(returned), &data); err != nil {
		return fmt.Errorf("read the returned profile: %w", err)
	}
	got, err := encode(data)
	if err != nil {
		return err
	}
	if got != written {
		return fmt.Errorf("the subscriber database returned another profile:\n%swritten was:\n%s", got, written)
	}
	return nil
}
