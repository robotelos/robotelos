// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

const (
	agentDraftPageSize  = 100
	maxAgentAPIResponse = 4 << 20
	agentDraftReadLimit = 30 * time.Second
)

// HTTPAgentDraftReader reads agent drafts through the public Control API REST gateway. The
// account and bearer token are supplied by trusted test composition; scenario data cannot
// configure credentials or an API destination.
type HTTPAgentDraftReader struct {
	baseURL string
	account string
	token   string
	client  *http.Client
}

// NewHTTPAgentDraftReader creates an authenticated public API reader bound to a trusted
// account. A nil client uses http.DefaultClient, which honors the request context for
// cancellation and deadlines.
func NewHTTPAgentDraftReader(baseURL, accountID, token string, client *http.Client) (*HTTPAgentDraftReader, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("invalid Control API base URL")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("the Control API bearer token is empty")
	}
	if strings.TrimSpace(accountID) == "" {
		return nil, errors.New("trusted Control API account ID is empty")
	}
	if client == nil {
		client = http.DefaultClient
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""
	return &HTTPAgentDraftReader{baseURL: strings.TrimRight(parsed.String(), "/"), account: accountID, token: token, client: client}, nil
}

// ListAgentDrafts lists agents across every public API page and then reads each current draft
// through GetAgentDraft. That endpoint is the source of the exact model-version pin. The
// Control API does not include a model parent ID in either response, so ModelID expectations
// cannot pass with this reader; it leaves ModelID empty rather than deriving it from the version
// ID. The API has no draft status field: Status marks the returned resource as a draft and says
// nothing about deployment status.
func (r *HTTPAgentDraftReader) ListAgentDrafts(ctx context.Context, accountID string) ([]AgentDraft, error) {
	if strings.TrimSpace(accountID) == "" {
		return nil, errors.New("list agent drafts: account ID is empty")
	}
	if accountID != r.account {
		return nil, fmt.Errorf("list agent drafts: account %q does not match trusted account %q", accountID, r.account)
	}
	ctx, cancel := context.WithTimeout(ctx, agentDraftReadLimit)
	defer cancel()
	accountPath := r.baseURL + "/api/v1/accounts/" + url.PathEscape(accountID)
	drafts := make([]AgentDraft, 0)
	seenTokens := map[string]bool{}
	pageToken := ""
	for {
		endpoint := accountPath + "/agents?pageSize=100"
		if pageToken != "" {
			endpoint += "&pageToken=" + url.QueryEscape(pageToken)
		}
		var listed controlplanev1.ListAgentsResponse
		if err := r.getProto(ctx, endpoint, &listed); err != nil {
			return nil, fmt.Errorf("list agents for account %q: %w", accountID, err)
		}
		for _, agent := range listed.GetAgents() {
			if agent == nil || agent.GetId() == "" {
				return nil, fmt.Errorf("list agents for account %q: response contains an agent without an ID", accountID)
			}
			draftPath := accountPath + "/agents/" + url.PathEscape(agent.GetId()) + "/draft"
			var current controlplanev1.AgentDraft
			if err := r.getProto(ctx, draftPath, &current); err != nil {
				return nil, fmt.Errorf("get draft for agent %q in account %q: %w", agent.GetId(), accountID, err)
			}
			if current.GetAgentId() != agent.GetId() {
				return nil, fmt.Errorf("get draft for agent %q in account %q: response identifies agent %q", agent.GetId(), accountID, current.GetAgentId())
			}
			drafts = append(drafts, AgentDraft{
				AccountID: accountID, ID: agent.GetId(), Name: agent.GetName(), Status: "draft",
				ModelVersionID: current.GetSpec().GetModelVersionId(),
			})
		}
		next := listed.GetNextPageToken()
		if next == "" {
			return drafts, nil
		}
		if seenTokens[next] || next == pageToken {
			return nil, fmt.Errorf("list agents for account %q: API repeated pagination token", accountID)
		}
		seenTokens[next] = true
		pageToken = next
	}
}

func (r *HTTPAgentDraftReader) getProto(ctx context.Context, endpoint string, dst proto.Message) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return fmt.Errorf("create Control API request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("request Control API: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("the Control API returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAgentAPIResponse+1))
	if err != nil {
		return fmt.Errorf("read Control API response: %w", err)
	}
	if len(body) > maxAgentAPIResponse {
		return fmt.Errorf("the Control API response exceeds %d bytes", maxAgentAPIResponse)
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(body, dst); err != nil {
		return fmt.Errorf("decode Control API response: %w", err)
	}
	return nil
}
