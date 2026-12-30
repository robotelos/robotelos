// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilityrules

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Policy reads the rules of an account at every question, so a rule that was replaced is not used again. It connects as the engine role.
type Policy struct{ db *sql.DB }

// New is the policy over the data database.
func New(db *sql.DB) *Policy { return &Policy{db: db} }

var _ taskplanner.Policy = (*Policy)(nil)

// Authorize implements taskplanner.Policy. A question without an account or a capability is refused; an error other than
// taskplanner.ErrNotAuthorized means that the rules could not be read, which is no permission.
func (p *Policy) Authorize(ctx context.Context, q taskplanner.Question) (taskplanner.Ruling, error) {
	if q.Account == "" || q.Capability == "" || (q.Server == "") != (q.Tool == "") {
		return taskplanner.Ruling{}, errors.New("capabilityrules: the question names no account, no capability or half a tool")
	}
	version, rules, err := p.read(ctx, q.Account)
	if err != nil {
		return taskplanner.Ruling{}, err
	}
	id, admits := RuleNoMatch, false // a policy without a rule admits nothing: it is not the same as no policy
	if version == 0 || len(rules) > 0 {
		id, admits = Decide(rules, q)
	}
	answer := taskplanner.Ruling{Rule: id, Version: version}
	if !admits {
		return answer, taskplanner.ErrNotAuthorized
	}
	return answer, nil
}

// read is the version of the account's policy and its rules, in one statement so that both are of one moment. Version 0 is an account
// without a policy.
func (p *Policy) read(ctx context.Context, account string) (int64, []Rule, error) {
	rows, err := p.db.QueryContext(ctx, `
		SELECT p.version, coalesce(r.rule_id, ''), coalesce(r.effect, ''), coalesce(r.person_id, ''), coalesce(r.capability, ''),
		       coalesce(r.class, ''), coalesce(r.server_id, ''), coalesce(r.tool, '')
		  FROM robotelos_capability_policies p
		  LEFT JOIN robotelos_capability_rules r ON r.account_id = p.account_id AND r.version = p.version
		 WHERE p.account_id = $1`, account)
	if err != nil {
		return 0, nil, fmt.Errorf("capabilityrules: read the rules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var version int64
	var rules []Rule
	for rows.Next() {
		var r Rule
		var effect string
		if err := rows.Scan(&version, &r.ID, &effect, &r.Principal, &r.Capability, &r.Class, &r.Server, &r.Tool); err != nil {
			return 0, nil, fmt.Errorf("capabilityrules: read a rule: %w", err)
		}
		if r.ID == "" {
			continue // a policy without a rule
		}
		r.Deny = effect != "ALLOW"
		rules = append(rules, r)
	}
	if err := rows.Err(); err != nil {
		return 0, nil, fmt.Errorf("capabilityrules: read the rules: %w", err)
	}
	return version, rules, nil
}
