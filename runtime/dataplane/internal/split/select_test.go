// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split_test

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
)

func active(percent int, match string) releasestore.Active {
	stable := `{"schemaVersion":4,"settings":{"strategy":"goal_task"}}`
	a := releasestore.Active{Stable: releasestore.Release{ReleaseID: "stable", Digest: fleet.ReleaseDigest([]byte(stable)), SchemaVersion: fleet.SupportedSchemaVersion, Artifact: stable}}
	if percent >= 0 {
		candidate := `{"schemaVersion":4,"settings":{"strategy":"goal_task"}}`
		a.Candidate = &releasestore.CandidateRelease{ReleaseID: "cand", Digest: fleet.ReleaseDigest([]byte(candidate)), SchemaVersion: fleet.SupportedSchemaVersion, Artifact: candidate, Percent: percent, Match: match}
	}
	return a
}

func conv(id string) split.Conversation { return split.Conversation{ID: id} }

func TestWithoutACandidateEveryConversationGetsTheStableRelease(t *testing.T) {
	c, err := split.Select(active(-1, ""), conv("c1"))
	if err != nil || c.Variant != split.Stable || c.Release.ReleaseID != "stable" {
		t.Fatalf("choice = %+v, %v", c, err)
	}
}

func TestZeroPercentNeverAndHundredPercentAlwaysChoosesTheCandidate(t *testing.T) {
	for i := range 500 {
		id := fmt.Sprintf("conv-%d", i)
		if c, _ := split.Select(active(0, ""), conv(id)); c.Variant != split.Stable {
			t.Fatalf("0%%: %s got %v", id, c.Variant)
		}
		if c, _ := split.Select(active(100, ""), conv(id)); c.Variant != split.Candidate || c.Release.ReleaseID != "cand" {
			t.Fatalf("100%%: %s got %v", id, c.Variant)
		}
	}
}

func TestTheSameConversationAlwaysGetsTheSameRelease(t *testing.T) {
	a := active(37, "")
	for i := range 200 {
		id := fmt.Sprintf("conv-%d", i)
		first, _ := split.Select(a, conv(id))
		for range 5 {
			if again, _ := split.Select(a, conv(id)); again.Variant != first.Variant {
				t.Fatalf("%s changed from %v to %v", id, first.Variant, again.Variant)
			}
		}
	}
}

func TestTheShareIsCloseToThePercentageOverManyConversations(t *testing.T) {
	const n = 40000
	for _, pct := range []int{1, 5, 10, 25, 50, 90} {
		a := active(pct, "")
		got := 0
		for i := range n {
			if c, _ := split.Select(a, conv(fmt.Sprintf("conversation-%d", i))); c.Variant == split.Candidate {
				got++
			}
		}
		share := float64(got) * 100 / n
		if share < float64(pct)-1 || share > float64(pct)+1 {
			t.Errorf("%d%%: %.2f%% of %d conversations", pct, share, n)
		}
	}
}

func TestRaisingThePercentageKeepsEveryoneAlreadyOnTheCandidate(t *testing.T) {
	for i := range 5000 {
		id := fmt.Sprintf("c-%d", i)
		low, _ := split.Select(active(10, ""), conv(id))
		high, _ := split.Select(active(30, ""), conv(id))
		if low.Variant == split.Candidate && high.Variant != split.Candidate {
			t.Fatalf("%s left the candidate when the share rose", id)
		}
	}
}

func TestEachCandidateSamplesItsOwnPopulation(t *testing.T) {
	a, b := active(10, ""), active(10, "")
	b.Candidate.ReleaseID = "other-candidate"
	both, either := 0, 0
	for i := range 20000 {
		x, _ := split.Select(a, conv(fmt.Sprintf("c-%d", i)))
		y, _ := split.Select(b, conv(fmt.Sprintf("c-%d", i)))
		if x.Variant == split.Candidate && y.Variant == split.Candidate {
			both++
		}
		if x.Variant == split.Candidate || y.Variant == split.Candidate {
			either++
		}
	}
	// Independent samples overlap about 1% of all conversations; the same sample would overlap 10%.
	if both > either/4 {
		t.Fatalf("the two candidates picked nearly the same conversations (%d of %d)", both, either)
	}
}

func TestTheShareAppliesWithinTheMatchingConversations(t *testing.T) {
	a := active(100, "robotelos.io/channel=preview")
	in, _ := split.Select(a, split.Conversation{ID: "c1", Attributes: split.Attributes{Channel: "preview"}})
	out, _ := split.Select(a, split.Conversation{ID: "c1", Attributes: split.Attributes{Channel: "web"}})
	none, _ := split.Select(a, conv("c1"))
	if in.Variant != split.Candidate || out.Variant != split.Stable || none.Variant != split.Stable {
		t.Fatalf("in=%v out=%v none=%v", in.Variant, out.Variant, none.Variant)
	}
	// A partial share applies inside the matching population only.
	b := active(50, "robotelos.io/channel=preview")
	cand, stable := 0, 0
	for i := range 4000 {
		if c, _ := split.Select(b, split.Conversation{ID: strconv.Itoa(i), Attributes: split.Attributes{Channel: "preview"}}); c.Variant == split.Candidate {
			cand++
		} else {
			stable++
		}
		if c, _ := split.Select(b, split.Conversation{ID: strconv.Itoa(i), Attributes: split.Attributes{Channel: "web"}}); c.Variant != split.Stable {
			t.Fatal("a conversation outside the match got the candidate")
		}
	}
	if cand < 1800 || cand > 2200 {
		t.Fatalf("candidate share inside the match: %d of 4000", cand)
	}
}

func TestMatchesUseTheCallerClassAndTheLabelsAnAuthenticatedCallerSet(t *testing.T) {
	a := active(100, "robotelos.io/caller-class=internal,cohort in (beta,staff)")
	good := split.Conversation{ID: "c", Attributes: split.Attributes{CallerClass: "internal", Labels: map[string]string{"cohort": "beta"}}}
	if c, err := split.Select(a, good); err != nil || c.Variant != split.Candidate {
		t.Fatalf("good = %+v, %v", c, err)
	}
	wrongClass := good
	wrongClass.Attributes.CallerClass = "customer"
	if c, _ := split.Select(a, wrongClass); c.Variant != split.Stable {
		t.Fatal("a customer matched an internal-only candidate")
	}
	missing := split.Conversation{ID: "c", Attributes: split.Attributes{CallerClass: "internal"}}
	if c, _ := split.Select(a, missing); c.Variant != split.Stable {
		t.Fatal("a conversation without the label matched")
	}
}

func TestACallerCannotForgeTheAttributesTheServerKnows(t *testing.T) {
	a := active(100, "robotelos.io/channel=preview")
	forged := split.Conversation{ID: "c", Attributes: split.Attributes{Channel: "web", Labels: map[string]string{"robotelos.io/channel": "preview"}}}
	if c, err := split.Select(a, forged); !errors.Is(err, split.ErrInvalidConversation) || c.Release.ReleaseID != "" {
		t.Fatalf("forged label = %+v, %v; want ErrInvalidConversation", c, err)
	}
}

func TestInvalidConversationsAreRefused(t *testing.T) {
	for name, c := range map[string]split.Conversation{
		"no id":         {},
		"huge id":       {ID: string(make([]byte, 300))},
		"bad label key": {ID: "c", Attributes: split.Attributes{Labels: map[string]string{"not a key": "x"}}},
		"bad value":     {ID: "c", Attributes: split.Attributes{Labels: map[string]string{"k": "-bad-"}}},
	} {
		if _, err := split.Select(active(50, ""), c); !errors.Is(err, split.ErrInvalidConversation) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestAMatchThatCannotBeReadServesTheStableReleaseAndSaysSo(t *testing.T) {
	c, err := split.Select(active(100, "team in ("), conv("c"))
	if !errors.Is(err, split.ErrInvalidMatch) || c.Variant != split.Stable || c.Release.ReleaseID != "stable" {
		t.Fatalf("choice = %+v, %v", c, err)
	}
}

// A cohort is placed in a bucket instead of the conversation (ADR 0063 decision 3): every conversation of one cohort runs the
// same variant, the share counts cohorts, and a rising share keeps every cohort already on the candidate.
func TestACohortRunsOneVariantInEveryConversation(t *testing.T) {
	inCohort := func(cohort string, i int) split.Conversation {
		return split.Conversation{ID: fmt.Sprintf("%s-segment-%d", cohort, i), Attributes: split.Attributes{Cohort: cohort}}
	}
	const cohorts = 2000
	onCandidate := map[string]bool{}
	for i := range cohorts {
		cohort := fmt.Sprintf("assistant-%d", i)
		first, err := split.Select(active(30, ""), inCohort(cohort, 0))
		if err != nil {
			t.Fatal(err)
		}
		for seg := 1; seg < 4; seg++ {
			if c, _ := split.Select(active(30, ""), inCohort(cohort, seg)); c.Variant != first.Variant {
				t.Fatalf("cohort %s: segment %d runs %s, segment 0 runs %s", cohort, seg, c.Variant, first.Variant)
			}
		}
		if first.Variant == split.Candidate {
			onCandidate[cohort] = true
			if split.Bucket("cand", cohort) >= 30 {
				t.Fatalf("cohort %s is on the candidate outside its share", cohort)
			}
		}
	}
	if share := float64(len(onCandidate)) / cohorts; share < 0.26 || share > 0.34 {
		t.Fatalf("%.3f of the cohorts are on the candidate, want about 0.30", share)
	}
	for cohort := range onCandidate {
		if c, _ := split.Select(active(60, ""), inCohort(cohort, 9)); c.Variant != split.Candidate {
			t.Fatalf("raising the share moved cohort %s off the candidate", cohort)
		}
	}
	long := split.Conversation{ID: "c", Attributes: split.Attributes{Cohort: strings.Repeat("x", split.MaxConversationIDBytes+1)}}
	if _, err := split.Select(active(30, ""), long); !errors.Is(err, split.ErrInvalidConversation) {
		t.Fatalf("an over-long cohort: %v", err)
	}
}
