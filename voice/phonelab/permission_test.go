// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/voice/caller"
)

// assisted is a call that has the assistant in it.
type assisted struct {
	t   *testing.T
	w   *world
	lab *Lab
	id  string
	me  caller.Person
}

// inCall runs test with a call that has the assistant in it, in virtual time and with the times of the lab for its permission.
func inCall(t *testing.T, authorityStopsAfter time.Duration, test func(c assisted)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := &world{}
		lab, _ := testLab(t, w)
		lab.cfg.AuthorityStopsAfter = authorityStopsAfter
		s, err := lab.StartShared(t.Context(), sharedRequest())
		if err != nil {
			t.Fatal(err)
		}
		me := lab.NewPerson()
		if err := me.Join(t.Context(), "", s.ID); err != nil {
			t.Fatal(err)
		}
		test(assisted{t, w, lab, s.ID, me})
	})
}

// peopleHearEachOther lets both speak. Their phones are the ones from the start of the call.
func peopleHearEachOther(t *testing.T, w *world, lab *Lab, id string) {
	t.Helper()
	c := lab.find(id)
	if c == nil {
		t.Fatal("the call is over")
	}
	for speaker, listener := range map[string]string{caller.ByUser: caller.ByOther, caller.ByOther: caller.ByUser} {
		before := c.ears[listener].count()
		if err := c.phones[speaker].Speak(t.Context(), tone(480, 2100)); err != nil {
			t.Fatal(err)
		}
		if c.ears[listener].count() != before+1 {
			t.Errorf("the %s does not hear the %s", listener, speaker)
		}
	}
	if steps := w.steps(); count(steps, "hang up user")+count(steps, "hang up other")+count(steps, "close room") != 0 {
		t.Errorf("the call did not go on: %q", steps)
	}
}

func report(t *testing.T, lab *Lab, id string) (r callReport) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(lab.cfg.Recordings, id, "call.json"))
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (r callReport) at(t *testing.T, name string) time.Duration {
	t.Helper()
	i := slices.IndexFunc(r.Steps, func(s step) bool { return s.Step == name })
	if i < 0 {
		t.Fatalf("no step %q in %+v", name, r.Steps)
	}
	return time.Duration(r.Steps[i].AtMS) * time.Millisecond
}

func TestTheAssistantStaysLongerThanItsPermission(t *testing.T) {
	inCall(t, 0, func(c assisted) {
		t, w, lab, id, me := c.t, c.w, c.lab, c.id, c.me
		for range 40 {
			time.Sleep(time.Second)
			if w.media.Err() != nil || count(w.steps(), "remove assistant") != 0 {
				t.Fatalf("the assistant left: %q", w.steps())
			}
		}
		w.soundEverywhere(tone(160, 6000))
		if n := len(me.AgentStretches()); n != 1 {
			t.Errorf("%d stretches, want the answer", n)
		}
		if err := lab.Dismiss(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if err := lab.Stop(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		checkReport(t, lab, id, "")
		if r := report(t, lab, id); r.at(t, "permission ended")-r.at(t, "assistant in") < 4*permission {
			t.Errorf("steps %+v", r.Steps)
		}
	})
}

// The proof of the lab: nobody sends the assistant away, and the people go on talking.
func TestTheAssistantLeavesByItselfWhenTheAuthorityStopsAnswering(t *testing.T) {
	const stops = 15 * time.Second
	inCall(t, stops, func(c assisted) {
		t, w, lab, id, me := c.t, c.w, c.lab, c.id, c.me
		time.Sleep(stops)
		if w.media.Err() != nil {
			t.Fatal("the assistant left while its permission was running")
		}
		time.Sleep(permission + time.Second)
		if w.media.Err() == nil {
			t.Fatal("the assistant is still in the call")
		}
		inOrder(t, w.steps(), "assistant starts", "assistant stops", "remove assistant")
		if len(w.legs) != 0 {
			t.Errorf("legs left: %v", w.legs)
		}
		heard := len(me.AgentStretches())
		peopleHearEachOther(t, w, lab, id)
		if len(me.AgentStretches()) != heard {
			t.Error("the other person counts as the assistant")
		}
		if err := lab.Dismiss(t.Context(), id); err != nil {
			t.Fatalf("a dismissal after it left: %v", err)
		}
		inOrder(t, w.steps(), "remove assistant", "other says 2004", "user says 2005")
		if err := lab.Stop(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if n := count(w.steps(), "assistant stops"); n != 1 {
			t.Errorf("the session was stopped %d times", n)
		}
		r := report(t, lab, id)
		in, ended, gone := r.at(t, "assistant in"), r.at(t, "permission ended"), r.at(t, "absence confirmed")
		// The last yes came in the 3 s before the authority stopped.
		if ended-in < stops+permission-renewal-time.Second || ended-in > stops+permission || gone < ended || gone > r.at(t, "dismissal asked") || r.Error != "" {
			t.Errorf("in at %v, ended at %v, gone at %v, error %q", in, ended, gone, r.Error)
		}
	})
}

func TestACallThatEndsFirstIsNotHeldByTheAuthority(t *testing.T) {
	inCall(t, time.Hour, func(c assisted) {
		t, w, lab, id := c.t, c.w, c.lab, c.id
		time.Sleep(2 * permission)
		began := time.Now()
		if err := lab.Stop(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(began); took > renewal || len(w.legs) != 0 {
			t.Errorf("stopped after %v, legs %v", took, w.legs)
		}
	})
}

// The permission ends while the voice session is starting. The session is stopped, and the setup says so.
func TestAPermissionThatEndsWhileTheSessionStarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &world{}
		lab, _ := testLab(t, w)
		w.starts = func() {
			if _, err := lab.current.consents.Consent(lab.current.scope.Owner, false); err != nil {
				t.Error(err)
			}
			time.Sleep(time.Second) // the leg is removed meanwhile
		}
		if _, err := lab.StartShared(t.Context(), sharedRequest()); err == nil {
			t.Fatal("the assistant is in without a permission")
		}
		steps := w.steps()
		inOrder(t, steps, "assistant starts", "assistant stops", "hang up user")
		if count(steps, "remove assistant") == 0 || len(w.legs) != 0 {
			t.Errorf("legs left: %v, %q", w.legs, steps)
		}
	})
}
