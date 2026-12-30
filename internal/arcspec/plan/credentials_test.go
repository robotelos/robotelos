// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"strings"
	"testing"
	"time"
)

// A plan comment is public, so text that looks like a credential never reaches it, and the error does not repeat it.
func TestPlanChangesRefuseCredentialsWithoutRepeatingThem(t *testing.T) {
	filler := strings.Repeat("aB3", 14)
	for name, value := range map[string]string{
		"GitHub token":              "ghp_" + filler[:36],
		"fine-grained GitHub token": "github_pat_" + filler[:40],
		"AWS key":                   "AKIA" + strings.Repeat("A1B2", 4),
		"private key":               "-----BEGIN RSA PRIVATE " + "KEY-----",
		"API key":                   "sk-" + filler[:40],
		"bearer header":             "Authorization: Bearer " + filler[:32],
		"password in a URL":         "postgres://admin:" + filler[:12] + "@db.example.test/app",
	} {
		t.Run(name, func(t *testing.T) {
			payload := validPayload()
			err := applyMutation(&payload, Mutation{Kind: "evidence.reference", TargetID: "E-01", Value: "log: " + value})
			if err == nil || !strings.Contains(err.Error(), "looks like a credential") || strings.Contains(err.Error(), value) {
				t.Errorf("mutation error = %v", err)
			}
			draft := Draft{Objective: "Use " + value}
			_, err = BuildPayload(GitHubIssue{Repository: "acme/repo", Number: 7, Body: "Scope"}, draft, time.Unix(0, 0))
			if err == nil || !strings.Contains(err.Error(), "looks like a credential") || strings.Contains(err.Error(), value) {
				t.Errorf("draft error = %v", err)
			}
		})
	}
}

func TestCredentialCheckAcceptsOrdinaryEvidence(t *testing.T) {
	for _, value := range []string{
		"https://github.com/robotelos/robotelos/actions/runs/52501026156/job/162426737862",
		"commit " + strings.Repeat("0123456789abcdef", 2) + "01234567 and digest " + strings.Repeat("ab", 32),
		"postgres://postgres:postgres@localhost:5432/postgres is the local test database",
		"risk-based task-oriented desk-research", "set GH_TOKEN before the run",
	} {
		if err := refuseCredentials(value); err != nil {
			t.Errorf("%q refused: %v", value, err)
		}
	}
}
