// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
)

// What a new thing is for (ADR 0059 decisions 4, 5 and 9, robotelos/robotelos#981). A taxi "to the dinner" is for a table that an earlier goal
// reserved. After the plan is made, code lists the person's current things of the types that the step's capability accepts, and a small
// question of its own asks the model which one is meant: a number of the list, none, or unclear. The model never sees or writes an
// identifier, and the planner's prompt does not change. A step that ends a thing (ending.go) is asked about in the same way, with a prompt
// of its own (ReferInput.Ends).

// RelationFor says that a thing exists because of another: the ride is for the reservation.
const RelationFor = "for"

// Reference says that what an ACTION makes can be for an earlier thing. The owner of the capability declares it; it is no input, because the
// provider has no use for it, and no part of what the planner's model is shown.
type Reference struct {
	// Relation is what the new thing is to the other: RelationFor.
	Relation string `json:"relation"`
	// Types are the types of the things it can be about (Thing.Type).
	Types []string `json:"types"`
	// Takes are the inputs that nobody has to give when the earlier thing has their value (take.go).
	Takes []Take `json:"takes,omitempty"`
}

func checkRefers(d CapabilityDef) error {
	r := d.Refers
	switch {
	case d.Makes == nil:
		return errors.New("only a capability that makes a thing can say what the thing is for")
	case r.Relation != RelationFor:
		return fmt.Errorf("the relation %q is not one that a capability can declare", r.Relation)
	case len(r.Types) == 0:
		return errors.New("a reference needs the types of the things it accepts")
	}
	for i, t := range r.Types {
		if !thingType.MatchString(t) || slices.Contains(r.Types[:i], t) {
			return fmt.Errorf("the type %q of a reference must be a lowercase word, named once", t)
		}
	}
	return checkTakes(d)
}

// MaxListedThings bounds the list that the model and the person choose from.
const MaxListedThings = 10

// ListedThing is one thing of the list, by what a person recognises it by. The place in the list is its number, from 1.
type ListedThing struct {
	Type   string                     `json:"type"`
	Starts string                     `json:"starts,omitempty"` // YYYY-MM-DDTHH:MM in the zone of the account
	Ends   string                     `json:"ends,omitempty"`
	Values map[string]json.RawMessage `json:"values,omitempty"`
}

// ReferInput is what the question is asked with: the words of the person, answers included, the step that makes the new thing, and the list.
type ReferInput struct {
	Request    string          `json:"request"`
	Now        time.Time       `json:"now"`
	Zone       string          `json:"zone"`
	Capability string          `json:"capability"`
	Input      json.RawMessage `json:"input"`
	Things     []ListedThing   `json:"things"`
	// More says that more things fit than are listed.
	More bool `json:"more,omitempty"`
	// Offered are the numbers of the things that the person was asked about, when the request holds the answer to that question.
	Offered []int `json:"offered,omitempty"`
	// Ends says that the step ends one of the things and makes none: the question is which one the person wants to be rid of.
	Ends bool `json:"ends,omitempty"`
	// Terms say what the types of the things mean. Without them the prompt says it itself, which is what the product uses; with them the
	// question has a prompt of its own (ADR 0062). There is none yet for a step that ends a thing.
	Terms []terms.Entry `json:"terms,omitempty"`
}

// Prompt is the prompt that the question is asked with.
func (in ReferInput) Prompt() prompts.Prompt {
	if in.Ends {
		return prompts.Ending()
	}
	if len(in.Terms) > 0 {
		return prompts.ReferTerms()
	}
	return prompts.Refer()
}

// The answers that are no number of the list.
const (
	ReferNone    = "none"
	ReferUnclear = "unclear"
)

// maxReferEnglish bounds the translation, which only leads the model to its answer and is not used.
const maxReferEnglish = 300

// RenderRefer builds the prompt of the question.
func RenderRefer(in ReferInput) (system, user string, err error) {
	if strings.TrimSpace(in.Request) == "" || len(in.Things) == 0 {
		return "", "", errors.New("taskplanner: a question for a thing needs a request and a list")
	}
	if in.Ends && len(in.Terms) > 0 {
		return "", "", errors.New("taskplanner: the question what to end takes no terms")
	}
	loc, err := time.LoadLocation(in.Zone)
	if err != nil {
		return "", "", fmt.Errorf("taskplanner: the zone of the question for a thing: %w", err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<now>%s</now>\n", in.Now.In(loc).Format("Monday 2006-01-02T15:04"))
	if len(in.Terms) > 0 {
		b.WriteString("<terms>\n")
		for _, t := range in.Terms {
			line, err := json.Marshal(t)
			if err != nil {
				return "", "", fmt.Errorf("taskplanner: encode a term: %w", err)
			}
			fmt.Fprintf(&b, "<term>%s</term>\n", readable(line))
		}
		b.WriteString("</terms>\n")
	}
	b.WriteString("<things>\n")
	for i, t := range in.Things {
		line, err := json.Marshal(t)
		if err != nil {
			return "", "", fmt.Errorf("taskplanner: encode a listed thing: %w", err)
		}
		fmt.Fprintf(&b, "<thing number=\"%d\">%s</thing>\n", i+1, readable(line))
	}
	b.WriteString("</things>\n")
	if in.More {
		b.WriteString("<more>the user has more things than these</more>\n")
	}
	if len(in.Offered) > 0 {
		numbers := make([]string, len(in.Offered))
		for i, n := range in.Offered {
			numbers[i] = strconv.Itoa(n)
		}
		fmt.Fprintf(&b, "<asked>the assistant asked whether the new step is for thing %s or for none; the request holds the answer</asked>\n", strings.Join(numbers, " or thing "))
	}
	input := in.Input
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	if in.Ends {
		fmt.Fprintf(&b, "<step>%s</step>\n", escape(in.Capability))
	} else {
		fmt.Fprintf(&b, "<new_step>%s %s</new_step>\n", escape(in.Capability), readable(input))
	}
	fmt.Fprintf(&b, "<request>%s</request>\n", escape(in.Request))
	return in.Prompt().Text, b.String(), nil
}

// readable is JSON as the model reads it: the signs that json.Marshal wrote as code points are signs again, and none of them opens a tag.
func readable(raw json.RawMessage) string {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if dec.Decode(&v) != nil || enc.Encode(v) != nil {
		return escape(string(raw))
	}
	return escape(strings.TrimSpace(out.String()))
}

// ReferSchema limits the answer to the numbers of a list of n things. The translation comes first, so that the answer is decided from it.
func ReferSchema(n int) (json.RawMessage, error) {
	answers := []string{ReferNone, ReferUnclear}
	for i := range n {
		answers = append(answers, strconv.Itoa(i+1))
	}
	raw, err := json.Marshal(ordered{
		{"type", "object"},
		{"required", []string{AnswerKey}},
		{"additionalProperties", false},
		{"properties", ordered{{AnswerKey, ordered{
			{"type", "object"},
			{"required", []string{"english", "thing"}},
			{"additionalProperties", false},
			{"properties", ordered{{"english", ordered{{"type", "string"}, {"maxLength", maxReferEnglish}}}, {"thing", enum(answers...)}}},
		}}}},
	})
	if err != nil {
		return nil, fmt.Errorf("taskplanner: encode the schema of the question for a thing: %w", err)
	}
	return raw, nil
}

// DecodeRefer reads the answer for a list of n things: ReferNone, ReferUnclear or a number from 1 to n, as written. Anything else, and a
// number that is not on the list, is malformed.
func DecodeRefer(raw json.RawMessage, n int) (string, error) {
	var a struct {
		English string `json:"english"`
		Thing   string `json:"thing"`
	}
	if err := strict(raw, &a); err != nil {
		return "", err
	}
	if a.Thing == ReferNone || a.Thing == ReferUnclear {
		return a.Thing, nil
	}
	if i, err := strconv.Atoi(a.Thing); err != nil || i < 1 || i > n || strconv.Itoa(i) != a.Thing {
		return "", fmt.Errorf("%w: %q is no thing of the list", ErrMalformed, a.Thing)
	}
	return a.Thing, nil
}
