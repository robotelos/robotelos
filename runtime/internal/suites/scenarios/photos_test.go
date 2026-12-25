//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/goalagent"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// PA-J08 (robotelos/robotelos#787, ADR 0057), slice 1: a photo the person shares in a message is read by photos.read. The person tells
// the assistant about the fault in a voice call, hangs up, and sends the photo from another client into the same conversation. The real
// provider finds the photo in the conversation's journal, a played photo reader answers, and code keeps a fact as read from the label
// only where its text writes it, as a word or number of its own. Two unrelated sources: the type label of a dishwasher and a till receipt.

// interpretSocial is a turn that asks for nothing.
const interpretSocial = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`

// photoCase is one source: what the person says in the call, the photo and its words, what the reader answers and what is told.
type photoCase struct {
	name, call, says string
	photo            []byte
	facts            []string
	read             []research.PhotoFact
	told             string // name=value/how, in the order asked
	unread           string
}

// jpegOf is a synthetic JPEG: the header net/http recognises, then the words, so that the played reader can tell photos apart.
func jpegOf(words string) []byte {
	return append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0}, words...)
}

func photoCases() []photoCase {
	return []photoCase{{
		name: "dishwasher label", call: "Meine Spülmaschine leckt, unten läuft Wasser raus.", says: "Hier ist das Typenschild, welches Modell ist das?",
		photo: jpegOf("type label of a dishwasher"), facts: []string{"maker", "model", "damage"},
		read: []research.PhotoFact{
			{Name: "maker", Value: "Bosch", How: research.HowLabel, Text: "BOSCH"},
			{Name: "model", Value: "SMV 4HTX 24E", How: research.HowLabel, Text: "E-Nr. SMV4HTX24E/12 FD 9907"},
			{Name: "damage", Value: "water at the bottom of the door", How: research.HowSeen},
			{Name: "serial", Value: "123", How: research.HowLabel, Text: "123"}, // not asked
		},
		told: "maker=Bosch/label | model=SMV 4HTX 24E/label | damage=water at the bottom of the door/seen",
	}, {
		name: "receipt", call: "Ich hab den Kassenbon vom Baumarkt fotografiert.", says: "Was hat das Dichtungsset gekostet und wann war das?",
		photo: jpegOf("receipt of a hardware store"), facts: []string{"total", "date", "shop", "card"},
		read: []research.PhotoFact{
			{Name: "Total", Value: "23,40", How: research.HowLabel, Text: "SUMME EUR 23,40"},
			{Name: "date", Value: "19.12.2026", How: research.HowLabel, Text: "19.12.2026 14:32"},
			{Name: "shop", Value: "3,40", How: research.HowLabel, Text: "SUMME EUR 23,40"}, // a part of a number: a guess
			{Name: "card", Value: "Visa", How: research.HowSeen},
		},
		told: "total=23,40/label | date=19.12.2026/label | shop=3,40/seen | card=Visa/seen",
	}}
}

// photoPlan reads the facts from the latest photo; the goal is reached when the photo was read.
func photoPlan(statement string, facts []string, earlier int) string {
	asked, _ := json.Marshal(facts)
	in := `{"facts":` + string(asked) + `}`
	if earlier > 0 {
		in = `{"facts":` + string(asked) + `,"earlier":` + string(rune('0'+earlier)) + `}`
	}
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + statement + `",
	  "successCriteria":[{"key":"read","fact":"photo.count","op":"exists"}]},
	  "steps":[{"key":"read","capability":"` + capabilities.PhotosRead + `","input":` + in + `,"dependsOn":[],
	  "produces":{"photo.facts":"facts","photo.guesses":"guesses","photo.count":"count","photo.unread":"unread","photo.photo":"photo","photo.retrieved_at":"retrieved_at"}}]}`
}

// photoReader is a played reader: it answers by the photo it is given and keeps every query.
type photoReader struct {
	mu      sync.Mutex
	answers map[string][]research.PhotoFact // by the bytes of the photo
	queries []research.PhotoQuery
}

func (r *photoReader) Read(_ context.Context, q research.PhotoQuery) ([]research.PhotoFact, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.queries = append(r.queries, q)
	return r.answers[string(q.Image)], nil
}

func (r *photoReader) asked() []research.PhotoQuery {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.queries)
}

// photoProviders are the real photos.read over the reader, with the budget in the world's database and the photos of the world's
// conversations, and a message to others, which reading must never use.
func photoProviders(w *world, reader *photoReader) map[string]engine.Provider {
	w.t.Helper()
	budget, err := research.NewLedgerBudget(pgtest.OpenDB(w.t, w.sch.Engine, 4), 0, 0)
	if err != nil {
		w.t.Fatal(err)
	}
	photos, err := research.NewPhotos(reader, research.Config{Source: "played", Budget: budget, RetryWait: 20 * time.Millisecond})
	if err != nil {
		w.t.Fatal(err)
	}
	photos.WithPhotos(capabilities.ConversationPhotos(w.conv))
	return map[string]engine.Provider{capabilities.PhotosRead: photos, "message.send": &Writer{}}
}

// toldFacts is the facts of the reached goal as name=value/how, and what was not read.
func toldFacts(w *world) (told, unread string) {
	out := w.toldOutputs()
	var lines []string
	for _, key := range []string{"photo.facts", "photo.guesses"} {
		facts, _ := out[key].([]any)
		for _, f := range facts {
			m, _ := f.(map[string]any)
			lines = append(lines, m["name"].(string)+"="+m["value"].(string)+"/"+m["how"].(string))
		}
	}
	var names []string
	if u, ok := out["photo.unread"].([]any); ok {
		for _, n := range u {
			names = append(names, n.(string))
		}
	}
	return strings.Join(lines, " | "), strings.Join(names, ", ")
}

// The person speaks in a call, hangs up, and sends the photo from a text client into the same conversation. The photo is read for the
// person who sent it: a value is told as read from the label only where the label's text writes it, the rest as seen, and what was
// not read is named. No model is given the photo's bytes, and nothing is sent to anyone.
func TestPAJ08_APhotoFromASecondClientIsReadAndOnlyWhatItsLabelWritesIsTakenAsRead(t *testing.T) {
	for _, pc := range photoCases() {
		t.Run(pc.name, func(t *testing.T) {
			w := newWorld(t, photoPlan(pc.says, pc.facts, 0))
			reader := &photoReader{answers: map[string][]research.PhotoFact{string(pc.photo): pc.read}}
			w.catalog = familyCatalog(t)
			w.providers = photoProviders(w, reader)
			turn := pc.says + " " + goalagent.PhotoNote
			w.interp.On(pc.call, interpretSocial).On(turn, InterpretWork)
			w.start(w.engine("engine-1", engine.Hooks{}))

			voice := telephoneScenarioClient(t, w, alice, "voice")
			call, err := voice.Start(w.ctx, "concierge", "Repair")
			if err != nil {
				t.Fatal(err)
			}
			if err := call.Send(w.ctx, pc.call); err != nil {
				t.Fatal(err)
			}
			w.eventually("the reply in the call", func() bool { return w.narr.Calls() >= 1 })
			if err := voice.Close(); err != nil { // the person hangs up
				t.Fatal(err)
			}
			phone, err := telephoneScenarioClient(t, w, alice, "text").Open(w.ctx, call.ID())
			if err != nil {
				t.Fatal(err)
			}
			if err := phone.Send(w.ctx, pc.says, robotelos.Photo(protocol.MediaJPEG, pc.photo)); err != nil {
				t.Fatal(err)
			}
			w.achieved()
			w.eventually("the goal to be told", func() bool { return w.narr.CallsWithKind("goal.achieved") >= 1 })

			told, unread := toldFacts(w)
			if told != pc.told || unread != pc.unread {
				t.Errorf("told %q, unread %q\nwant %q, %q", told, unread, pc.told, pc.unread)
			}
			asked := reader.asked()
			if len(asked) != 1 || !bytes.Equal(asked[0].Image, pc.photo) || asked[0].MediaType != protocol.MediaJPEG || !slices.Equal(asked[0].Facts, pc.facts) {
				t.Fatalf("the reader was asked %+v", asked)
			}
			if !slices.Contains(w.interp.Seen(), turn) {
				t.Errorf("the interpreter was not told of the photo: %q", w.interp.Seen())
			}
			// The planner plans the person's words: the note is no part of them, so it can ground no value.
			for _, r := range w.model.Requests() {
				if strings.Contains(string(r.Input), goalagent.PhotoNote) {
					t.Errorf("the planner's request holds the note: %.300s", r.Input)
				}
			}
			// No model is given the photo: not the planner, not the narrator, not the interpreter, neither its bytes nor as JSON writes them.
			encoded, payload := base64.StdEncoding.EncodeToString(pc.photo), string(pc.photo[11:])
			var given []string
			for _, r := range w.model.Requests() {
				given = append(given, string(r.Input))
			}
			for _, r := range w.narr.Requests() {
				raw, _ := json.Marshal(r)
				given = append(given, string(raw))
			}
			given = append(given, w.interp.Seen()...)
			for _, in := range given {
				if strings.Contains(in, encoded) || strings.Contains(in, payload) || strings.Contains(in, encoded[:12]) {
					t.Fatalf("a model was given the photo: %.200s", in)
				}
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'message.send'`); n != 0 {
				t.Errorf("%d messages: reading a photo sends nothing", n)
			}
			if n := w.narr.CallsWithKind("goal.achieved"); n != 1 {
				t.Errorf("told %d times", n)
			}
		})
	}
}

// In a group, the person's goal reads the person's own photo, never the later one of somebody else; and when the person shared none,
// the read is refused and no photo of another is read. A part that claims to be a JPEG and is none is refused by the server.
func TestPAJ08_OnlyThePersonsOwnPhotoIsReadInAGroup(t *testing.T) {
	const asks = "Welches Modell steht auf meinem Foto?"
	own, theirs := jpegOf("alice's label"), jpegOf("bob's label")
	for _, tc := range []struct {
		name     string
		aliceHas bool
	}{{"the person shared one", true}, {"only somebody else shared one", false}} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t, photoPlan(asks, []string{"model"}, 0))
			reader := &photoReader{answers: map[string][]research.PhotoFact{
				string(own):    {{Name: "model", Value: "XR-7", How: research.HowLabel, Text: "Type XR-7"}},
				string(theirs): {{Name: "model", Value: "BOB-1", How: research.HowLabel, Text: "BOB-1"}},
			}}
			w.catalog, w.providers = familyCatalog(t), photoProviders(w, reader)
			w.interp.On(asks, InterpretWork)
			w.start(w.engine("engine-1", engine.Hooks{}))
			conv, err := w.client.StartGroup(w.ctx, "Repair", "concierge")
			if err != nil {
				t.Fatal(err)
			}
			if err := conv.Invite(w.ctx, bob.ID, ""); err != nil {
				t.Fatal(err)
			}
			bconv, err := telephoneScenarioClient(t, w, bob, "text").Join(w.ctx, conv.ID())
			if err != nil {
				t.Fatal(err)
			}
			var agent string
			for _, p := range conv.Participants() {
				if p.Kind == "agent" {
					agent = p.ID
				}
			}
			if tc.aliceHas {
				if err := conv.Send(w.ctx, "", robotelos.Photo(protocol.MediaJPEG, own)); err != nil { // no mention: the agent does not answer
					t.Fatal(err)
				}
			}
			if err := bconv.Send(w.ctx, "", robotelos.Photo(protocol.MediaJPEG, theirs)); err != nil {
				t.Fatal(err)
			}
			if err := bconv.Send(w.ctx, "", robotelos.Photo(protocol.MediaJPEG, []byte("not a picture at all"))); err == nil {
				t.Error("a part that is no JPEG was accepted as one")
			}
			if err := conv.Send(w.ctx, asks, robotelos.Mention(agent)); err != nil {
				t.Fatal(err)
			}
			if tc.aliceHas {
				w.achieved()
				w.eventually("the goal to be told", func() bool { return w.narr.CallsWithKind("goal.achieved") >= 1 })
				if told, _ := toldFacts(w); told != "model=XR-7/label" {
					t.Errorf("told %q", told)
				}
			} else {
				w.eventually("the read to be refused and the run to end", func() bool {
					return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1 AND state = 'FAILED'`, capabilities.PhotosRead) >= 1 &&
						w.str(`SELECT status FROM robotelos_engine_runs`) != "RUNNING"
				})
				if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`); n != 0 {
					t.Errorf("%d goals achieved without the person's photo", n)
				}
				// Refused once, never tried again, and the reader was never asked.
				if n := w.count(`SELECT max(attempt) FROM robotelos_engine_operations WHERE capability = $1`, capabilities.PhotosRead); n != 1 {
					t.Errorf("the read was tried %d times, want 1: a refusal is not retried", n)
				}
				if n := len(reader.asked()); n != 0 {
					t.Errorf("the reader was asked %d times", n)
				}
			}
			for _, q := range reader.asked() {
				if !bytes.Equal(q.Image, own) {
					t.Errorf("a photo of somebody else was read: %q", q.Image)
				}
			}
		})
	}
}

// The specs send the photo with the person's first message; the state says what was told and what the reader was given.
func init() {
	for _, pc := range photoCases() {
		id := map[string]string{"dishwasher label": "proactive-photo-dishwasher", "receipt": "proactive-photo-receipt"}[pc.name]
		proactiveProfiles[id] = profile{
			plan: func() string { return photoPlan(pc.says, pc.facts, 0) }, catalog: familyCatalog, photo: pc.photo,
			providers: func(w *world, _ *Source) map[string]engine.Provider {
				reader := &photoReader{answers: map[string][]research.PhotoFact{string(pc.photo): pc.read}}
				w.outside = func() map[string]string {
					told, unread := toldFacts(w)
					asked := reader.asked()
					return map[string]string{
						"told_facts": told, "told_unread": unread, "photo_reads": strconv.Itoa(len(asked)),
						"read_the_shared_photo": strconv.FormatBool(len(asked) == 1 && bytes.Equal(asked[0].Image, pc.photo)),
					}
				}
				return photoProviders(w, reader)
			},
		}
	}
}
