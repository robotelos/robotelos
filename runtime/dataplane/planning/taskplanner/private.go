// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
)

// Private says which entries of a QUERY's result are told only to the person themselves (ADR 0056 decision 7, robotelos/robotelos#993):
// the appointment in a private letter, what they set up in another conversation. The provider returns every entry and marks the private
// ones. Where others read along, or nobody knows who does, the engine takes them out before it keeps the result, and counts them
// (private.go in package engine). The owner of the capability declares it; the model never sees it.
type Private struct {
	// Member is the member of an entry that marks it as private: true, or left out.
	Member string `json:"member"`
	// Hidden is the output with how many entries were taken out. The engine writes it, and only when there are some.
	Hidden string `json:"hidden"`
	// Lists are the outputs that can hold a private entry.
	Lists []PrivateList `json:"lists"`
}

// PrivateList is an output that is a list of objects. The provider returns the whole list and none of the numbers about it, because
// they depend on what is taken out: the engine counts it, and then cuts it to AtMost entries.
type PrivateList struct {
	Output string `json:"output"`
	// Repeats says that every entry is also in another of the lists, so that it is not counted twice as hidden.
	Repeats bool `json:"repeats,omitempty"`
	// Refs is an output with one value for each entry, in the same order (Presentation.Refs).
	Refs string `json:"refs,omitempty"`
	// Count is the output with how many entries there are, before the list is cut. With By it is an object: how many there are for each
	// value of that member.
	Count string `json:"count,omitempty"`
	By    string `json:"by,omitempty"`
	// AtMost is how many entries are kept; zero keeps all.
	AtMost int `json:"atMost,omitempty"`
}

func checkPrivate(d CapabilityDef) error {
	p := d.Private
	switch {
	case d.Kind != KindQuery:
		return errors.New("only a QUERY has private entries")
	case d.SharedAnswer:
		return errors.New("an answer with private entries depends on who asks, so it is not shared")
	case p.Member == "" || len(p.Lists) == 0:
		return errors.New("private entries need the member that marks them and the lists that hold them")
	case !slices.Contains(d.OptionalOutputs, p.Hidden):
		return fmt.Errorf("the number of hidden entries is in %q, which is not an optional output", p.Hidden)
	}
	named, counted := []string{p.Hidden}, false
	for _, l := range p.Lists {
		counted = counted || !l.Repeats
		if l.AtMost < 0 || l.By != "" && l.Count == "" {
			return fmt.Errorf("the list %q needs a bound that is not negative, and an output for what it counts by a member", l.Output)
		}
		for _, out := range []string{l.Output, l.Refs, l.Count} {
			switch {
			case out == "" && l.Output != "":
				continue
			case !slices.Contains(d.Outputs, out):
				return fmt.Errorf("the private entries name %q, which is not an output", out)
			case slices.Contains(named, out):
				return fmt.Errorf("the private entries name the output %q twice", out)
			}
			named = append(named, out)
		}
		if v := d.Presents; v != nil && v.From == l.Output && v.Refs != l.Refs {
			return fmt.Errorf("the widget finds the entries of %q by %q, and the private entries by %q", l.Output, v.Refs, l.Refs)
		}
	}
	if !counted {
		return errors.New("every list repeats another one, so nothing counts what is hidden")
	}
	return nil
}

// Marks says whether the result has an entry that is private.
func (p Private) Marks(result json.RawMessage) (bool, error) {
	_, lists, err := p.read(result)
	for _, l := range lists {
		if slices.Contains(l.private, true) {
			return true, err
		}
	}
	return false, err
}

// Told is the result as it may be told: whole to the person alone, and otherwise without its private entries, which are counted.
func (p Private) Told(result json.RawMessage, alone bool) (json.RawMessage, error) {
	fields, lists, err := p.read(result)
	if err != nil {
		return nil, err
	}
	hidden := 0
	for i, l := range lists {
		decl := p.Lists[i]
		entries, refs := []json.RawMessage{}, []json.RawMessage{}
		for j, e := range l.entries {
			if l.private[j] && !alone {
				if !decl.Repeats {
					hidden++
				}
				continue
			}
			entries = append(entries, e)
			if decl.Refs != "" {
				refs = append(refs, l.refs[j])
			}
		}
		if decl.Count != "" {
			if fields[decl.Count], err = counted(entries, decl.By); err != nil {
				return nil, fmt.Errorf("the list %q: %w", decl.Output, err)
			}
		}
		if decl.AtMost > 0 && len(entries) > decl.AtMost {
			entries, refs = entries[:decl.AtMost], refs[:min(len(refs), decl.AtMost)]
		}
		if fields[decl.Output], err = encoded(entries); err != nil {
			return nil, err
		}
		if decl.Refs != "" {
			if fields[decl.Refs], err = encoded(refs); err != nil {
				return nil, err
			}
		}
	}
	delete(fields, p.Hidden) // only the engine says it
	if hidden > 0 {
		fields[p.Hidden] = json.RawMessage(strconv.Itoa(hidden))
	}
	return encoded(fields)
}

// privateList is one list of a result: its entries, which of them are private, and what identifies each.
type privateList struct {
	entries, refs []json.RawMessage
	private       []bool
}

// read takes the lists out of the result. Its errors name outputs and hold no value: what cannot be read may be private.
func (p Private) read(result json.RawMessage) (map[string]json.RawMessage, []privateList, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(result, &fields) != nil || fields == nil {
		return nil, nil, errors.New("the result is not an object")
	}
	lists := make([]privateList, len(p.Lists))
	for i, decl := range p.Lists {
		l := &lists[i]
		if json.Unmarshal(fields[decl.Output], &l.entries) != nil {
			return nil, nil, fmt.Errorf("the output %q is not a list", decl.Output)
		}
		if decl.Refs != "" && (json.Unmarshal(fields[decl.Refs], &l.refs) != nil || len(l.refs) != len(l.entries)) {
			return nil, nil, fmt.Errorf("the output %q does not have one value for each entry of %q", decl.Refs, decl.Output)
		}
		for _, e := range l.entries {
			var members map[string]json.RawMessage
			private := false
			if json.Unmarshal(e, &members) != nil || members == nil {
				return nil, nil, fmt.Errorf("the list %q has an entry that is not an object", decl.Output)
			}
			if mark, ok := members[p.Member]; ok && (json.Unmarshal(mark, &private) != nil || string(mark) == "null") {
				return nil, nil, fmt.Errorf("the list %q has an entry whose %q is neither true nor false", decl.Output, p.Member)
			}
			l.private = append(l.private, private)
		}
	}
	return fields, lists, nil
}

// counted is how many entries there are, for each value of the member by when it is given.
func counted(entries []json.RawMessage, by string) (json.RawMessage, error) {
	if by == "" {
		return json.RawMessage(strconv.Itoa(len(entries))), nil
	}
	n := map[string]int{}
	for _, e := range entries {
		var members map[string]json.RawMessage
		_ = json.Unmarshal(e, &members) // read has checked that it is an object
		v, ok := plainValue(members[by])
		if !ok {
			return nil, fmt.Errorf("an entry has no %q to be counted by", by)
		}
		n[v]++
	}
	return encoded(n)
}

func encoded(v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("write the result: %w", err)
	}
	return raw, nil
}
