// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	counterName = "robotelos_ims_as_messages_total"

	originating = "originating" // the side of the subscriber who calls
	terminating = "terminating" // the side of the subscriber who is called
)

// counter names one counter of the server: what it did with which messages.
type counter struct{ result, direction, method string }

type counters map[counter]int

// The server counts an answer without a direction. An answer can also be a late repeat of an earlier one.
var (
	passedAnswer = counter{"forwarded_response", "unknown", "INVITE"}
	lateAnswer   = counter{"dropped_via", "unknown", "INVITE"}
)

func passedInvite(side string) counter { return counter{"forwarded_request", side, "INVITE"} }

func (c counter) String() string { return c.result + " " + c.direction + " " + c.method }

func compareCounters(a, b counter) int { return strings.Compare(a.String(), b.String()) }

var counterLine = regexp.MustCompile(
	`^` + counterName + `\{result="([a-z0-9_]+)",direction="([a-z]+)",method="([A-Za-z]+)"\} ([0-9]+)$`)

// parseCounters reads the page /metrics.
func parseCounters(page string) (counters, error) {
	found, described := make(counters), false
	for line := range strings.Lines(page) {
		line := strings.TrimRight(line, "\r\n")
		described = described || line == "# TYPE "+counterName+" counter"
		if !strings.HasPrefix(line, counterName) {
			continue
		}
		fields := counterLine.FindStringSubmatch(line)
		if fields == nil {
			return nil, fmt.Errorf("unexpected counter line: %s", line)
		}
		key := counter{fields[1], fields[2], fields[3]}
		if _, twice := found[key]; twice {
			return nil, fmt.Errorf("unexpected second counter line: %s", line)
		}
		count, err := strconv.Atoi(fields[4])
		if err != nil {
			return nil, fmt.Errorf("unexpected counter line: %w", err)
		}
		found[key] = count
	}
	if !described {
		return nil, errors.New("/metrics does not describe " + counterName)
	}
	return found, nil
}

// settledCounters reads the counters until they have not changed for one second. A late message still counts.
func settledCounters(ctx context.Context, read func(context.Context) (counters, error)) (counters, error) {
	const quiet, limit = time.Second, 20 * time.Second
	start := time.Now()
	latest, err := read(ctx)
	if err != nil {
		return nil, err
	}
	for since := start; time.Since(since) < quiet; {
		if time.Since(start) >= limit {
			return nil, problem(proofMissing, "the counters of the Application Server did not come to rest within %v", limit)
		}
		time.Sleep(100 * time.Millisecond)
		next, err := read(ctx)
		if err != nil {
			return nil, err
		}
		if !maps.Equal(next, latest) {
			latest, since = next, time.Now()
		}
	}
	return latest, nil
}

// describeCounters gives one line for each counter. after is nil when the server did not answer any more.
func describeCounters(before, after counters) string {
	var text strings.Builder
	if after == nil {
		text.WriteString("The counters after the call could not be read.\n")
	}
	all := make(counters)
	maps.Copy(all, before)
	maps.Copy(all, after)
	for _, key := range slices.SortedFunc(maps.Keys(all), compareCounters) {
		count := "?"
		if after != nil {
			count = strconv.Itoa(after[key])
		}
		fmt.Fprintf(&text, "%v: %d -> %s\n", key, before[key], count)
	}
	if text.Len() == 0 {
		return "The server counted nothing.\n"
	}
	return text.String()
}

// rose returns the counters that went up during the call. A repeat over UDP raises a counter too, so only the names decide.
func (c call) rose() (map[counter]bool, error) {
	up := make(map[counter]bool)
	for key, count := range c.before {
		if c.after[key] < count {
			return nil, c.problem(wrongCounters, "the counter %v fell from %d to %d", key, count, c.after[key])
		}
	}
	for key, count := range c.after {
		if count > c.before[key] {
			up[key] = true
		}
	}
	return up, nil
}

// serverPassedInvite checks that the server passed on the INVITE for this side alone, and an answer to it.
func (c call) serverPassedInvite(side string) error {
	up, err := c.rose()
	if err != nil {
		return err
	}
	if err := c.invitesCounted(up, passedInvite(side)); err != nil {
		return err
	}
	if !up[passedAnswer] {
		return c.problem(wrongCounters, "no answer came back through the Application Server")
	}
	return nil
}

// serverWasNotAsked checks that the server saw no INVITE. It drops some requests before it reads their method.
func (c call) serverWasNotAsked() error {
	up, err := c.rose()
	if err != nil {
		return err
	}
	if err := c.invitesCounted(up); err != nil {
		return err
	}
	for key := range up {
		if key.result == "dropped_untrusted" || key.result == "dropped_malformed" {
			return c.problem(wrongCounters, "the Application Server dropped a request: %v", key)
		}
	}
	return nil
}

// serverRefused checks that the server answered 500 for this side and did not pass on the INVITE. The ACK to its own answer
// shows that the core received the 500.
func (c call) serverRefused(side string) error {
	up, err := c.rose()
	if err != nil {
		return err
	}
	delete(up, lateAnswer)
	if err := c.invitesCounted(up, counter{"answered_500", side, "INVITE"}); err != nil {
		return err
	}
	for key := range up {
		if key.result == "dropped_own_ack" && key.method == "ACK" {
			return nil
		}
	}
	return c.problem(wrongCounters, "the Application Server got no ACK for its 500, so nothing shows that the core received it")
}

// listCounters writes the names for a person.
func listCounters(keys iter.Seq[counter]) string {
	var names []string
	for key := range keys {
		names = append(names, key.String())
	}
	if names == nil {
		return "nothing"
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// invitesCounted compares the counters of INVITEs. A late answer to the call before this one can be among them.
func (c call) invitesCounted(up map[counter]bool, expected ...counter) error {
	var counted []counter
	for key := range up {
		if key.method == "INVITE" && key != passedAnswer {
			counted = append(counted, key)
		}
	}
	slices.SortFunc(counted, compareCounters)
	if !slices.Equal(counted, expected) {
		return c.problem(wrongCounters, "the Application Server counted the INVITE as %v, expected %v", counted, expected)
	}
	return nil
}

// serverCountedOnly checks that the server counted these messages and no other.
func (c call) serverCountedOnly(expected ...counter) error {
	up, err := c.rose()
	if err != nil {
		return err
	}
	sawInvite := false
	var more, missing []counter
	for key := range up {
		sawInvite = sawInvite || key.method == "INVITE"
		if !slices.Contains(expected, key) {
			more = append(more, key)
		}
	}
	for _, key := range expected {
		if !up[key] {
			missing = append(missing, key)
		}
	}
	slices.SortFunc(more, compareCounters)
	switch {
	case !sawInvite:
		return c.problem(proofMissing, "the proof is missing: the Application Server counted no INVITE")
	case more != nil:
		return c.problem(wrongCounters, "the Application Server counted more than it should: %v", more)
	case missing != nil:
		return c.problem(wrongCounters, "the Application Server did not count %v", missing)
	}
	return nil
}
