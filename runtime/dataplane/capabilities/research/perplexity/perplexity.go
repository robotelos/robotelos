// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package perplexity adapts the Perplexity Search API (POST /search, https://docs.perplexity.ai/api-reference/search-post, read on
// 2026-12-22) to research.Searcher. It uses the ranked results only: planning and writing stay with Robotelos.
package perplexity

import (
	"context"
	"net/http"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

const (
	// DefaultURL is the address of the service.
	DefaultURL = "https://api.perplexity.ai"
	// CostMicros is the list price of one answered request on 2026-12-22: 5 US dollars for 1000, whatever the number of results.
	CostMicros = 5000

	tokensPerPage = 400 // more than web.search shows of a page
	pagesMost     = 20  // of a web search, by the documentation
)

// Client is a research.Searcher over the Search API.
type Client struct{ at *research.Endpoint }

var _ research.Searcher = (*Client)(nil)

// New builds the client. client may be nil.
func New(base string, key research.Secret, client *http.Client) (*Client, error) {
	if base == "" {
		base = DefaultURL
	}
	at, err := research.NewEndpoint(base, "/search", key, client)
	if err != nil {
		return nil, err
	}
	return &Client{at: at}, nil
}

type request struct {
	Query         string `json:"query"`
	MaxResults    int    `json:"max_results"`
	TokensPerPage int    `json:"max_tokens_per_page"`
	Country       string `json:"country,omitempty"`
	Recency       string `json:"search_recency_filter,omitempty"`
}

type response struct {
	Results []struct {
		Title   string `json:"title"`
		URL     string `json:"url"`
		Snippet string `json:"snippet"`
		Date    string `json:"date"`
	} `json:"results"`
}

// Search implements research.Searcher. Only the query, the country and the age go out: nothing about who asks.
func (c *Client) Search(ctx context.Context, q research.Query) ([]research.Page, error) {
	var got response
	if err := c.at.Post(ctx, request{Query: q.Text, MaxResults: min(max(q.Max, 1), pagesMost), TokensPerPage: tokensPerPage, Country: q.Country, Recency: q.Recency}, &got); err != nil {
		return nil, err
	}
	pages := make([]research.Page, 0, len(got.Results))
	for _, r := range got.Results {
		pages = append(pages, research.Page{Title: r.Title, URL: r.URL, Text: r.Snippet, Published: r.Date})
	}
	return pages, nil
}
