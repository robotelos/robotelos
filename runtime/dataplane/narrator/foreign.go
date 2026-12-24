// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/foreign"
)

// ContactModel says which contact details a person asks for, from their words alone.
type ContactModel interface {
	Contacts(ctx context.Context, words string) (kinds []string, err error)
}

// askTimeout bounds the question to the ContactModel: the message does not wait longer to say a number.
const askTimeout = 10 * time.Second

// RenderWords is what a ContactModel reads: the person's words as data.
func RenderWords(words string) string { return "<input>" + Escape(truncate(words, 2048)) + "</input>" }

// Shield is the facts without the contact details in what others wrote (package foreign), but for the kinds the person asked for. The
// address of a source stays, for it is what the person can check. The model m is asked only when there is something to take out; without
// one, or when it fails, the person is taken to have asked for none.
func Shield(ctx context.Context, m ContactModel, facts []Fact) []Fact {
	var words []string
	for _, f := range facts {
		if text, ok := f.Data["text"].(string); ok && f.Kind == KindUserMessage {
			words = append(words, text)
		}
	}
	said := strings.Join(words, "\n")
	hide := func(asked []string) ([]Fact, bool) {
		out, hid := slices.Clone(facts), false
		for i, f := range out {
			if data, some := foreign.Hide(f.Data, asked, said); some {
				out[i].Data, hid = data, true
			}
		}
		return out, hid
	}
	out, hid := hide(nil)
	if !hid {
		for i := range out {
			out[i].Data = foreign.Unmarked(out[i].Data)
		}
		return out
	}
	if m == nil || said == "" {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	asked, err := m.Contacts(ctx, said)
	if err != nil || len(asked) == 0 {
		return out
	}
	out, _ = hide(asked)
	return out
}
