// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package compat

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/ims/compat/catalog"
	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
)

// wireCase is one case of the catalog. run returns "" for a pass, an entry of observations for a failure, and an error
// for a broken test.
type wireCase struct {
	id  string
	run func(context.Context, *bench) (string, error)
}

const (
	// ownRouteOnly starts the observation of the second step of RQ_V_005.
	ownRouteOnly = "own-route-only-"
	// These start the observations of the second and third step of RS_V_002.
	ownPortOnly = "own-port-only-"
	ownHostOnly = "own-host-only-"
	// controlObservation starts the observation of a control that arrived changed.
	controlObservation = "control-"

	dropped            = "dropped"
	ownRouteKept       = "own-route-kept"
	laterRoutesChanged = "later-routes-changed"
	laterRouteDropped  = "later-route-dropped"
	bodyChanged        = "body-changed"
	bodyDropped        = "body-dropped"
	noMaxForwards      = "forwarded-without-max-forwards"
	maxForwards        = "max-forwards-"

	// The place where the message arrived follows these.
	ownViaKept = "own-via-kept-at-"
	viaChanged = "changed-via-header-at-"
)

// observations is the closed list of failures. Each names what the server did. A behavior that is not here is an error
// until somebody has looked at it and added it.
var observations = append([]string{
	dropped,
	"forwarded-to-core",
	"forwarded-to-other",
	"forwarded-to-core-and-forwarded-to-core",
	"forwarded-to-core-and-forwarded-to-other",
	"forwarded-to-other-and-forwarded-to-other",
	"483-at-core",
	"483-at-sender-and-483-at-sender",
	"500-at-core",
	ownRouteOnly + "500-at-core",
	ownPortOnly + "forwarded-to-core",
	ownHostOnly + "forwarded-to-core",
	ownRouteKept,
	ownViaKept + "core",
	ownViaKept + "other",
	laterRoutesChanged,
	laterRouteDropped,
	bodyChanged,
	bodyDropped,
	noMaxForwards,
	maxForwards + "1",
	maxForwards + "5",
	maxForwards + "69",
}, changedObservations()...)

// changedObservations are the failures of a message that arrived as another message.
func changedObservations() []string {
	var list []string
	for _, step := range []string{"", ownRouteOnly, ownPortOnly, ownHostOnly, controlObservation} {
		for _, part := range []string{"start-line", "from-header", "to-header", "call-id-header", "cseq-header", "via-header"} {
			for _, at := range []role{sender, core, other} {
				list = append(list, step+"changed-"+part+"-at-"+at.String())
			}
		}
	}
	return list
}

// runCase runs one case and refuses an observation that is not in the list.
func runCase(ctx context.Context, b *bench, c wireCase) (string, error) {
	observation, err := c.run(ctx, b)
	if err != nil {
		return "", fmt.Errorf("%s: %w", c.id, err)
	}
	if observation != "" && !slices.Contains(observations, observation) {
		return "", fmt.Errorf("%s: the observation %q is not in the list", c.id, observation)
	}
	return observation, nil
}

// describe says what arrived where, for example forwarded-to-core or 500-at-core, or changed-start-line-at-core for a
// message that is not the same any more. Every case judges what arrived by this text, so none can miss such a change.
func describe(arrived []arrival) string {
	if len(arrived) == 0 {
		return dropped
	}
	var parts []string
	slices.SortStableFunc(arrived, func(a, b arrival) int { return int(a.at - b.at) })
	for _, a := range arrived {
		switch part := a.changed(); {
		case part != "":
			parts = append(parts, fmt.Sprintf("changed-%s-at-%s", part, a.at))
		case a.isAnswer():
			parts = append(parts, fmt.Sprintf("%d-at-%s", a.status(), a.at))
		default:
			parts = append(parts, "forwarded-to-"+a.at.String())
		}
	}
	return strings.Join(parts, "-and-")
}

// onlyForwarded returns the forwarded message if it is the only thing that arrived and is at the wanted peer. Anything
// else is an observation.
func onlyForwarded(arrived []arrival, to role) (arrival, string) {
	if observation := describe(arrived); observation != "forwarded-to-"+to.String() {
		return arrival{}, observation
	}
	return arrived[0], ""
}

// routed returns the two Route entries that the server asks for, and the other headers.
func (b *bench) routed(extra ...header) []header {
	return append([]header{{"Route", b.ownRoute()}, {"Route", b.coreRoute()}}, extra...)
}

var hops70 = header{"Max-Forwards", "70"}

// imsBody has an element with a line end and a space, which a server that rewrites XML would change.
const (
	imsBody     = "<?xml version=\"1.0\"?>\r\n<ims-3gpp version=\"1\">\r\n  <example note='555' />\r\n</ims-3gpp>\r\n"
	imsBodyType = "application/3gpp-ims+xml"
)

// cases are the cases of the catalog that this suite runs. In the routed requests the Request-URI names other, so a
// server that follows it instead of Route is seen.
var cases = []wireCase{
	{"sip-cc-pr-mp-rq-v-002", func(ctx context.Context, b *bench) (string, error) {
		arrived, err := b.invite(ctx, sender, b.uri(other), b.routed(header{"Max-Forwards", "0"}), "")
		if err != nil {
			return "", err
		}
		if observation := describe(arrived); observation != "483-at-sender" {
			return observation, nil
		}
		return "", nil
	}},
	{"sip-cc-pr-mp-rq-v-005", func(ctx context.Context, b *bench) (string, error) {
		observation, err := ownRouteRemoved(ctx, b, sender, b.uri(other), b.routed(hops70))
		if observation != "" || err != nil {
			return observation, err
		}
		// Without a second entry the Request-URI says where to go, and it names the core.
		observation, err = ownRouteRemoved(ctx, b, sender, b.uri(core), []header{{"Route", b.ownRoute()}, hops70})
		if observation != "" {
			observation = ownRouteOnly + observation
		}
		return observation, err
	}},
	{"sip-cc-pr-mp-rq-v-006", func(ctx context.Context, b *bench) (string, error) {
		// The port is the one of other, and maddr is its address.
		_, port, _ := strings.Cut(b.address(other), ":")
		arrived, err := b.invite(ctx, sender, "sip:+15550123@example.com:"+port+";maddr=127.0.0.1", []header{hops70}, "")
		if err != nil {
			return "", err
		}
		_, observation := onlyForwarded(arrived, other)
		return observation, nil
	}},
	maxForwardsCase("sip-cc-pr-mp-rq-v-011", "5", "4"),
	maxForwardsCase("sip-cc-pr-mp-rq-v-012", "1", "0"),
	maxForwardsCase("sip-cc-pr-mp-rq-v-013", "", "any"),
	maxForwardsCase("sip-cc-pr-mp-rq-v-014", "", "70"),
	{"sip-cc-pr-mp-rs-v-001", func(ctx context.Context, b *bench) (string, error) {
		arrived, err := b.respond(ctx, sender, []string{b.ownAddress(), b.address(other)}, nil, "")
		if err != nil {
			return "", err
		}
		// The Via entries are checked first, so that a response at the wrong peer does not hide a wrong list.
		for _, a := range arrived {
			got, want := a.list("Via"), a.sent.list("Via")[1:]
			switch {
			case a.changed() != "" || slices.Equal(got, want):
			case strings.Contains(strings.Join(got, " "), b.ownAddress()):
				return ownViaKept + a.at.String(), nil
			default:
				return viaChanged + a.at.String(), nil
			}
		}
		_, observation := onlyForwarded(arrived, other)
		return observation, nil
	}},
	// The first Via entry is foreign in host and port, then only in the host, then only in the port. A server that
	// compares only one of the two is seen in the second or third step. The first step names other, so a server that sends
	// the response there is seen too. The entries of the other steps name no address, and only a message at the core shows.
	{"sip-cc-pr-mp-rs-v-002", func(ctx context.Context, b *bench) (string, error) {
		_, ownPort, _ := strings.Cut(b.ownAddress(), ":")
		_, foreignPort, _ := strings.Cut(b.address(other), ":")
		for _, step := range []struct{ prefix, via string }{
			{"", b.address(other)},
			{ownPortOnly, "other.example.com:" + ownPort},
			{ownHostOnly, ownHost + ":" + foreignPort},
		} {
			observation, err := notForwarded(ctx, b, []string{step.via, b.address(core)})
			if err != nil {
				return "", err
			}
			if observation != "" {
				return step.prefix + observation, nil
			}
		}
		return "", nil
	}},
	{"sip-cc-pr-mp-rs-v-004", func(ctx context.Context, b *bench) (string, error) {
		return notForwarded(ctx, b, []string{b.ownAddress()})
	}},
	{"isc-own-route-removed", func(ctx context.Context, b *bench) (string, error) {
		return ownRouteRemoved(ctx, b, core, b.uri(other), b.routed(hops70))
	}},
	// The server in the next entry is the core, as in a phone network. The case does not show what happens when the
	// entry names another server.
	{"isc-routed-by-next-route", func(ctx context.Context, b *bench) (string, error) {
		arrived, err := b.invite(ctx, core, b.uri(other), b.routed(hops70), "")
		if err != nil {
			return "", err
		}
		_, observation := onlyForwarded(arrived, core)
		return observation, nil
	}},
	{"isc-other-routes-kept", func(ctx context.Context, b *bench) (string, error) {
		const third, fourth, fifth = "<sip:third.example.com;lr;x=1>", "<sip:fourth.example.com;lr>", "<sip:fifth.example.com;lr>"
		arrived, err := b.invite(ctx, core, b.uri(other), []header{
			{"Route", b.ownRoute() + ", " + b.coreRoute() + ", " + third}, {"Route", fourth}, {"Route", fifth}, hops70,
		}, "")
		if err != nil {
			return "", err
		}
		m, observation := onlyForwarded(arrived, core)
		if observation != "" {
			return observation, nil
		}
		// Whether the own entry is gone is another case.
		got := slices.DeleteFunc(m.list("Route"), b.isOwnRoute)
		return laterRoutes(got, m.sent.list("Route")[1:]), nil
	}},
	{"isc-ims-body-kept", func(ctx context.Context, b *bench) (string, error) {
		arrived, err := b.invite(ctx, core, b.uri(other), b.routed(hops70, header{"Content-Type", imsBodyType}), imsBody)
		if err != nil {
			return "", err
		}
		return bodyKept(arrived), nil
	}},
	{"isc-ims-body-kept-in-response", func(ctx context.Context, b *bench) (string, error) {
		arrived, err := b.respond(ctx, core, []string{b.ownAddress(), b.address(core)}, []header{{"Content-Type", imsBodyType}}, imsBody)
		if err != nil {
			return "", err
		}
		return bodyKept(arrived), nil
	}},
	{"isc-no-fork", func(ctx context.Context, b *bench) (string, error) {
		arrived, err := b.invite(ctx, core, b.uri(other), b.routed(hops70, header{"Request-Disposition", "no-fork"}), "")
		if err != nil {
			return "", err
		}
		_, observation := onlyForwarded(arrived, core)
		return observation, nil
	}},
}

// isOwnRoute finds the entry of the server in any spelling that keeps its address.
func (b *bench) isOwnRoute(entry string) bool { return strings.Contains(entry, b.ownAddress()) }

// laterRoutes compares the Route entries that arrived with the ones after the entry of the server.
func laterRoutes(got, want []string) string {
	switch {
	case slices.Equal(got, want):
		return ""
	case len(got) < len(want):
		return laterRouteDropped
	default:
		return laterRoutesChanged
	}
}

// ownRouteRemoved sends an INVITE whose first Route entry is the server. It must arrive at the core with exactly the
// other entries.
func ownRouteRemoved(ctx context.Context, b *bench, from role, uri string, headers []header) (string, error) {
	arrived, err := b.invite(ctx, from, uri, headers, "")
	if err != nil {
		return "", err
	}
	m, observation := onlyForwarded(arrived, core)
	if observation != "" {
		return observation, nil
	}
	got := m.list("Route")
	if slices.ContainsFunc(got, b.isOwnRoute) {
		return ownRouteKept, nil
	}
	return laterRoutes(got, m.sent.list("Route")[1:]), nil
}

// maxForwardsCase sends an INVITE with Max-Forwards sent, or without it if sent is empty. It must arrive with want,
// which can be "any".
func maxForwardsCase(id, sent, want string) wireCase {
	return wireCase{id, func(ctx context.Context, b *bench) (string, error) {
		headers := b.routed()
		if sent != "" {
			headers = b.routed(header{"Max-Forwards", sent})
		}
		arrived, err := b.invite(ctx, sender, b.uri(other), headers, "")
		if err != nil {
			return "", err
		}
		m, observation := onlyForwarded(arrived, core)
		if observation != "" {
			return observation, nil
		}
		switch got := m.values("Max-Forwards"); {
		case len(got) == 0:
			return noMaxForwards, nil
		case len(got) == 1 && (want == "any" || got[0] == want):
			return "", nil
		default:
			return maxForwards + strings.Join(got, "-and-"), nil
		}
	}}
}

// notForwarded sends a response with these Via entries. It must arrive nowhere. The control has the Via entries of a
// response that the server has to forward and is the same otherwise: if it does not arrive either, the silence says
// nothing about the Via entries. If it arrives as another message, the server fails.
func notForwarded(ctx context.Context, b *bench, vias []string) (string, error) {
	arrived, err := b.respond(ctx, sender, vias, nil, "")
	if err != nil {
		return "", err
	}
	control, err := b.respond(ctx, sender, []string{b.ownAddress(), b.address(core)}, nil, "")
	if err != nil {
		return "", err
	}
	if len(control) == 0 {
		return "", errors.New("the control did not arrive")
	}
	if len(arrived) != 0 {
		return describe(arrived), nil
	}
	if slices.ContainsFunc(control, func(a arrival) bool { return a.changed() != "" }) {
		return controlObservation + describe(control), nil
	}
	return "", nil
}

// bodyKept checks that the IMS XML body arrived at the core as it was sent.
func bodyKept(arrived []arrival) string {
	m, observation := onlyForwarded(arrived, core)
	switch {
	case observation != "":
		return observation
	case m.body == "":
		return bodyDropped
	case m.body != imsBody || !slices.Equal(m.values("Content-Type"), []string{imsBodyType}):
		return bodyChanged
	default:
		return ""
	}
}

func caseIDs() []string {
	var ids []string
	for _, c := range cases {
		ids = append(ids, c.id)
	}
	return ids
}

func loadCatalog(t *testing.T) telephony.Catalog {
	t.Helper()
	loaded, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

// A deviation without a case here would be a claim that nothing measures.
func TestCasesAndDeviationsBelongTogether(t *testing.T) {
	loaded := loadCatalog(t)
	ids := caseIDs()
	if len(ids) != 16 {
		t.Errorf("the suite has %d cases, want 16", len(ids))
	}
	for i, id := range ids {
		if !slices.ContainsFunc(loaded.Cases, func(c telephony.CatalogCase) bool { return c.ID == id }) {
			t.Errorf("case %s is not in the catalog", id)
		}
		if slices.Contains(ids[:i], id) {
			t.Errorf("case %s stands twice", id)
		}
	}
	for _, d := range loaded.Deviations {
		if !slices.Contains(ids, d.Case) || !slices.Contains(observations, d.Observation) {
			t.Errorf("the suite cannot measure the deviation %+v", d)
		}
	}
}
