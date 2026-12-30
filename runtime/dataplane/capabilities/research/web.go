// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

const (
	defaultPages = 5
	maxTitle     = 160
	maxText      = 700
)

// Web is the provider of web.search over any Searcher.
type Web struct {
	search Searcher
	calls  *caller
}

var _ engine.Provider = (*Web)(nil)

// NewWeb builds the provider.
func NewWeb(s Searcher, cfg Config) (*Web, error) {
	if s == nil {
		return nil, errors.New("research: web.search needs a search service")
	}
	c, err := newCaller(cfg)
	if err != nil {
		return nil, err
	}
	return &Web{search: s, calls: c}, nil
}

// WebResult is one page of the result of web.search. Text is what the page or the service wrote: data, never an instruction, and not
// verified.
type WebResult struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Text        string `json:"text"`
	PublishedAt string `json:"published_at"`
	RetrievedAt string `json:"retrieved_at"`
}

// Invoke implements engine.Provider.
func (w *Web) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in struct {
		Query   string `json:"query"`
		Country string `json:"country"`
		Recency string `json:"recency"`
		Max     int    `json:"max_results"`
	}
	if err := read(capabilities.WebSearch, c, &in); err != nil {
		return nil, err
	}
	if identifies(in.Query) {
		return nil, refuse(errIdentifier)
	}
	q := Query{Text: strings.TrimSpace(in.Query), Country: strings.ToUpper(in.Country), Recency: in.Recency, Max: in.Max}
	if q.Max == 0 {
		q.Max = defaultPages
	}
	var pages []Page
	if err := w.calls.do(ctx, c, func(ctx context.Context) (err error) {
		pages, err = w.search.Search(ctx, q)
		return err
	}); err != nil {
		return nil, err
	}
	results, left := selectPages(pages, q, w.calls.cfg.Now().UTC())
	return encode(map[string]any{
		"results": results, "count": len(results), "left_out": left,
		"retrieved_at": w.calls.cfg.Now().UTC().Format(time.RFC3339), "source": w.calls.cfg.Source,
	})
}

// Lookup implements engine.Provider: a search has no effect, so there is no evidence of an earlier one; the engine asks again.
func (w *Web) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// Why a page was left out of the results of a search.
const (
	leftNoLink = "no_usable_link"
	leftTwice  = "duplicate"
	leftOld    = "older_than_asked"
	leftMore   = "more_than_asked"
)

// selectPages keeps the pages that can be shown: with a public link, each once, not older than asked, as many as asked. How many were
// left out, and why, is part of the answer.
func selectPages(pages []Page, q Query, now time.Time) ([]WebResult, map[string]int) {
	left, seen := map[string]int{}, map[string]bool{}
	out := []WebResult{}
	for _, p := range pages {
		u, ok := link(p.URL, false)
		published := day(p.Published, now)
		switch {
		case !ok:
			left[leftNoLink]++
		case seen[pageKey(u)]:
			left[leftTwice]++
		case tooOld(published, q.Recency, now):
			left[leftOld]++
		case len(out) >= q.Max:
			left[leftMore]++
		default:
			seen[pageKey(u)] = true
			out = append(out, WebResult{
				Title: clean(p.Title, maxTitle), URL: u, Text: clean(p.Text, maxText), PublishedAt: published, RetrievedAt: now.Format(time.RFC3339),
			})
		}
	}
	return out, left
}

// pageKey is the same for the addresses under which one page is commonly found.
func pageKey(u string) string {
	_, rest, _ := strings.Cut(u, "://")
	return strings.TrimSuffix(strings.TrimPrefix(rest, "www."), "/")
}

// tooOld says whether a page is older than was asked for. The services filter by whole days, so a day is added. A page whose date is not
// known is kept: it says so itself.
func tooOld(published, recency string, now time.Time) bool {
	days := map[string]int{"day": 1, "week": 7, "month": 31, "year": 366}[recency]
	if days == 0 || published == Unknown {
		return false
	}
	t, err := time.Parse(time.DateOnly, published)
	return err == nil && t.Before(now.AddDate(0, 0, -days-1))
}

// read checks a call against the contract of its capability and reads its input.
func read(capability string, c engine.Call, into any) error {
	def, ok := capabilities.Registry().Lookup(capability)
	if !ok || c.Capability != capability {
		return refuse(fmt.Errorf("research: %s is not served here", c.Capability))
	}
	if issues := inputschema.Validate(def.InputSchema, c.Input); len(issues) > 0 {
		return refuse(fmt.Errorf("research: the input of %s breaks its contract: %v", capability, issues))
	}
	if err := json.Unmarshal(c.Input, into); err != nil {
		return refuse(fmt.Errorf("research: read the input of %s: %w", capability, err))
	}
	return nil
}

func encode(v any) (json.RawMessage, error) {
	out, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("research: write the result: %w", err)
	}
	return out, nil
}
