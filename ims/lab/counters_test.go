// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"context"
	"maps"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	metricsHead = "# HELP robotelos_ims_as_messages_total text\n# TYPE robotelos_ims_as_messages_total counter\n"
	metricsLine = `robotelos_ims_as_messages_total{result="forwarded_request",direction="originating",method="INVITE"} 12` + "\n"
)

var (
	byCaller  = passedInvite(originating)
	toCallee  = passedInvite(terminating)
	refused   = counter{"answered_500", originating, "INVITE"}
	dropped   = counter{"dropped_via", "unknown", "INVITE"}
	untrusted = counter{"dropped_untrusted", "unknown", "unknown"}
	malformed = counter{"dropped_malformed", "unknown", "unknown"}
	passedAck = counter{"forwarded_request", "unknown", "ACK"}
)

// callWith returns a call during which these counters rose, each by a different number.
func callWith(keys ...counter) call {
	after := make(counters)
	for i, key := range keys {
		after[key] = i + 1
	}
	return call{token: testToken, before: counters{}, after: after}
}

func TestTheCountersOfThePageAreRead(t *testing.T) {
	const other = "robotelos_ims_as_read_errors_total 3\n"
	for page, want := range map[string]counters{metricsHead + metricsLine + other: {byCaller: 12}, metricsHead + other: {}} {
		found, err := parseCounters(page)
		if err != nil || found == nil || !maps.Equal(found, want) {
			t.Errorf("counters = %v, %v, want %v", found, err, want)
		}
	}
}

func TestAnUnexpectedPageIsRefused(t *testing.T) {
	change := func(old, replacement string) string {
		return metricsHead + strings.Replace(metricsLine, old, replacement, 1)
	}
	for page, want := range map[string]string{
		"":                             "does not describe",
		metricsLine:                    "does not describe",
		change("method=", "verb="):     "unexpected counter line",
		change("12", "1.5"):            "unexpected counter line",
		change("12", "-1"):             "unexpected counter line",
		change(`",method="INVITE`, ""): "unexpected counter line",
		metricsHead + "robotelos_ims_as_messages_total 4\n": "unexpected counter line",
		metricsHead + metricsLine + metricsLine:             "unexpected second counter line",
	} {
		if _, err := parseCounters(page); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, want %q for the page\n%s", err, want, page)
		}
	}
}

func TestLateCountersAreWaitedFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		found, err := settledCounters(t.Context(), func(context.Context) (counters, error) {
			switch passed := time.Since(start); {
			case passed < 800*time.Millisecond:
				return counters{byCaller: 1}, nil
			case passed < 1600*time.Millisecond:
				return counters{byCaller: 1, passedAnswer: 1}, nil
			}
			return counters{byCaller: 1, passedAnswer: 2}, nil
		})
		if err != nil || found[passedAnswer] != 2 {
			t.Errorf("counters = %v, %v", found, err)
		}
		if waited := time.Since(start); waited < 2600*time.Millisecond {
			t.Errorf("they were taken as settled after %v", waited)
		}
	})
}

func TestCountersThatNeverRestAreAProblem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		count := 0
		_, err := settledCounters(t.Context(), func(context.Context) (counters, error) {
			count++
			return counters{byCaller: count}, nil
		})
		wantProblem(t, err, proofMissing, "did not come to rest within 20s")
	})
}

func TestTheCountersOfACallAreKeptAsText(t *testing.T) {
	before := counters{byCaller: 1}
	after := counters{byCaller: 1, toCallee: 2}
	both := "forwarded_request originating INVITE: 1 -> 1\nforwarded_request terminating INVITE: 0 -> 2\n"
	if text := describeCounters(before, after); text != both {
		t.Errorf("text = %q, want %q", text, both)
	}
	died := "The counters after the call could not be read.\nforwarded_request originating INVITE: 1 -> ?\n"
	if text := describeCounters(before, nil); text != died {
		t.Errorf("text = %q, want %q", text, died)
	}
	if text := describeCounters(counters{}, counters{}); text != "The server counted nothing.\n" {
		t.Errorf("text = %q", text)
	}
}

func TestTheServerPassesTheInviteForOneSide(t *testing.T) {
	// The ACK of a refused call passes the server too.
	if err := callWith(byCaller, passedAnswer, passedAck).serverPassedInvite(originating); err != nil {
		t.Error(err)
	}
	laterCall := call{
		before: counters{byCaller: 1, passedAnswer: 2},
		after:  counters{byCaller: 1, passedAnswer: 4, toCallee: 3},
	}
	if err := laterCall.serverPassedInvite(terminating); err != nil {
		t.Error(err)
	}
	for name, c := range map[string]call{
		"nothing":          callWith(),
		"the other side":   callWith(toCallee, passedAnswer),
		"both sides":       callWith(byCaller, toCallee, passedAnswer),
		"no side":          callWith(passedInvite("unknown"), passedAnswer),
		"refused as well":  callWith(byCaller, refused, passedAnswer),
		"only another ACK": callWith(passedAck, passedAnswer),
	} {
		t.Run(name, func(t *testing.T) {
			wantProblem(t, c.serverPassedInvite(originating), wrongCounters, "counted the INVITE as")
		})
	}
	wantProblem(t, callWith(byCaller).serverPassedInvite(originating), wrongCounters, "no answer came back")
}

func TestTheServerIsNotAskedWithoutARule(t *testing.T) {
	earlier := counters{byCaller: 1, untrusted: 1}
	for _, c := range []call{callWith(), callWith(passedAnswer), {before: earlier, after: earlier}} {
		if err := c.serverWasNotAsked(); err != nil {
			t.Error(err)
		}
	}
	for _, key := range []counter{byCaller, toCallee, refused, dropped} {
		wantProblem(t, callWith(key).serverWasNotAsked(), wrongCounters, "counted the INVITE as ["+key.String()+"]")
	}
	for _, key := range []counter{untrusted, malformed} {
		wantProblem(t, callWith(key).serverWasNotAsked(), wrongCounters, "dropped a request: "+key.String())
	}
}

func TestACounterThatFallsIsAProblem(t *testing.T) {
	for _, after := range []counters{{byCaller: 1}, {}} {
		c := call{before: counters{byCaller: 2}, after: after}
		wantProblem(t, c.serverWasNotAsked(), wrongCounters, "fell from 2")
		wantProblem(t, c.serverPassedInvite(originating), wrongCounters, "fell from 2")
		wantProblem(t, c.serverCountedOnly(byCaller), wrongCounters, "fell from 2")
	}
}

func TestTheServerCountsOnlyWhatIsExpected(t *testing.T) {
	setup := []counter{byCaller, passedAnswer}
	if err := callWith(setup...).serverCountedOnly(setup...); err != nil {
		t.Error(err)
	}
	laterCall := call{
		before: counters{toCallee: 1, passedAnswer: 2, passedAck: 1},
		after:  counters{toCallee: 3, passedAnswer: 7, passedAck: 1},
	}
	if err := laterCall.serverCountedOnly(toCallee, passedAnswer); err != nil {
		t.Error(err)
	}
	for _, extra := range []counter{toCallee, dropped, untrusted, malformed, passedAck, {"answered_500", "unknown", "BYE"}} {
		c := callWith(byCaller, passedAnswer, extra)
		wantProblem(t, c.serverCountedOnly(setup...), wrongCounters, "more than it should: ["+extra.String()+"]")
	}
	for i, missing := range setup {
		c := callWith(setup[1-i])
		wantProblem(t, c.serverCountedOnly(setup...), wrongCounters, "did not count ["+missing.String()+"]")
	}
	for _, c := range []call{callWith(), callWith(passedAck)} {
		wantProblem(t, c.serverCountedOnly(setup...), proofMissing, "the proof is missing")
	}
}

func TestTheServerRefusesTheCall(t *testing.T) {
	ownAck := counter{"dropped_own_ack", "unknown", "ACK"}
	for _, c := range []call{callWith(refused, ownAck), callWith(refused, ownAck, passedAnswer, lateAnswer)} {
		if err := c.serverRefused(originating); err != nil {
			t.Error(err)
		}
	}
	toCalleeRefused := counter{"answered_500", terminating, "INVITE"}
	if err := callWith(toCalleeRefused, ownAck).serverRefused(terminating); err != nil {
		t.Error(err)
	}
	for name, c := range map[string]call{
		"nothing":           callWith(ownAck),
		"passed on as well": callWith(refused, byCaller, ownAck),
		"the other side":    callWith(toCalleeRefused, ownAck),
		"another method":    callWith(counter{"answered_500", originating, "BYE"}, ownAck),
	} {
		t.Run(name, func(t *testing.T) {
			wantProblem(t, c.serverRefused(originating), wrongCounters, "counted the INVITE as")
		})
	}
	for _, other := range []counter{passedAnswer, {"dropped_route", originating, "ACK"}, {"dropped_own_ack", "unknown", "BYE"}} {
		wantProblem(t, callWith(refused, other).serverRefused(originating), wrongCounters, "no ACK for its 500")
	}
	fell := call{before: counters{refused: 2}, after: counters{refused: 1}}
	wantProblem(t, fell.serverRefused(originating), wrongCounters, "fell from 2")
}
