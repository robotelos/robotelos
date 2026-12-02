// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

// Asking Prometheus through the datasource proxy of Grafana (docs/architecture/stress-test-plan.md,
// ST15b). The address and token rules are those of the annotations.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// maxAnswer bounds the body of one answer.
const maxAnswer = 8 << 20

// Query asks every expression as an instant query at the time at and returns the answers by the
// names of exprs. It finds the data source by its type and refuses more than one of Prometheus.
// What went wrong is in the answers: Unreachable when there was no backend to ask, else Error.
func (g Grafana) Query(ctx context.Context, exprs map[string]string, at time.Time) map[string]Answer {
	answers, _ := g.QueryWithSources(ctx, exprs, at)
	return answers
}

// QueryWithSources is Query that also says which data sources the one list it read has, for the
// links of the findings.
func (g Grafana) QueryWithSources(ctx context.Context, exprs map[string]string, at time.Time) (map[string]Answer, Sources) {
	out := make(map[string]Answer, len(exprs))
	var src Sources
	all := func(a Answer) (map[string]Answer, Sources) {
		for name := range exprs {
			out[name] = a
		}
		return out, src
	}
	if len(exprs) == 0 {
		return out, src
	}
	base, err := g.base()
	if err != nil {
		return all(Answer{Error: err.Error()})
	}
	src, failed := g.datasources(ctx, base)
	if failed != nil {
		return all(*failed)
	}
	proxy := base + "/api/datasources/proxy/uid/" + url.PathEscape(src.Prometheus) + "/api/v1/query?"
	for name, expr := range exprs {
		q := url.Values{"query": {expr}, "time": {strconv.FormatFloat(float64(at.UnixMilli())/1000, 'f', 3, 64)}}
		out[name] = g.ask(ctx, proxy+q.Encode())
	}
	return out, src
}

func (g Grafana) ask(ctx context.Context, address string) Answer {
	status, body, err := g.get(ctx, address)
	switch {
	case err != nil:
		return Answer{Unreachable: true, Error: err.Error()}
	case status == http.StatusOK:
		return ParseAnswer(body)
	case status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout:
		return Answer{Unreachable: true, Error: answered(status)}
	}
	// Prometheus says in its body what is wrong with a query. Nothing else of a body is repeated.
	why := answered(status)
	if json.Valid(body) {
		if a := ParseAnswer(body); a.Error != "" {
			why += ": " + a.Error
		}
	}
	return Answer{Error: why}
}

func answered(status int) string {
	return "Grafana answered " + strconv.Itoa(status) + " " + http.StatusText(status)
}

// datasources reads the list of data sources. The answer, when there is one, is that to every
// query: there is not exactly one Prometheus to ask.
func (g Grafana) datasources(ctx context.Context, base string) (Sources, *Answer) {
	unreachable := func(why string) (Sources, *Answer) {
		return Sources{}, &Answer{Unreachable: true, Error: "list datasources: " + why}
	}
	status, body, err := g.get(ctx, base+"/api/datasources")
	if err != nil {
		return unreachable(err.Error())
	}
	if status != http.StatusOK {
		return unreachable(answered(status))
	}
	var list []struct{ UID, Type string }
	if err := json.Unmarshal(body, &list); err != nil {
		return unreachable("the answer is not a list of datasources")
	}
	src := Sources{Listed: true}
	var uids []string
	for _, d := range list {
		switch {
		case d.UID == "":
		case d.Type == "prometheus":
			uids = append(uids, d.UID)
		case d.Type == "tempo":
			src.Tempo = append(src.Tempo, d.UID)
		}
	}
	switch len(uids) {
	case 1:
		src.Prometheus = uids[0]
		return src, nil
	case 0:
		return src, &Answer{Error: "Grafana has no Prometheus datasource"}
	}
	return src, &Answer{Error: fmt.Sprintf("Grafana has %d Prometheus datasources; which one to ask is not known", len(uids))}
}

// get follows no redirect, so the token goes to the given server only.
func (g Grafana) get(ctx context.Context, address string) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return 0, nil, errors.New("the request could not be built")
	}
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		// Without the address, which holds the whole expression.
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return 0, nil, fmt.Errorf("ask Grafana: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return 0, nil, fmt.Errorf("read the answer of Grafana: %w", err)
	}
	return resp.StatusCode, body, nil
}
