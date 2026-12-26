// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package calendarhttp reads the busy times of an owner's calendar and enters appointments there, through a service that speaks a small
// contract of ours (ADR 0057 decisions 7 and 8):
//
//   - POST /v1/calendar/busy with a research.BusyQuery, answered with {"busy": [research.BusyTime, ...]}: only the times, never what
//     or with whom;
//   - POST /v1/calendar/appointments with a research.AppointmentRequest, answered with {"id": "..."}: entered once under its key, and
//     the same id when asked again with that key;
//   - POST /v1/calendar/appointments/lookup with {"owner": "...", "key": "..."}, answered with {"id": "...", "found": true|false}.
//
// An appointment the owner or the calendar removes before its time is reported to the engine through the signed observation ingress
// (ADR 0052) under the key appointment/{id} with {"status": "cancelled"}. An operator wires it to the owner's calendar. No such service
// ships with Robotelos.
package calendarhttp

import (
	"context"
	"net/http"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

// Client speaks the contract.
type Client struct{ busy, keep, lookup *research.Endpoint }

var _ research.Calendar = (*Client)(nil)

// New builds a client of the service at base. key, when set, is sent as a bearer token.
func New(base string, key research.Secret, client *http.Client) (*Client, error) {
	c := &Client{}
	for _, e := range []struct {
		path string
		at   **research.Endpoint
	}{{"/v1/calendar/busy", &c.busy}, {"/v1/calendar/appointments", &c.keep}, {"/v1/calendar/appointments/lookup", &c.lookup}} {
		at, err := research.NewEndpoint(base, e.path, key, client)
		if err != nil {
			return nil, err
		}
		*e.at = at
	}
	return c, nil
}

// Busy implements research.Calendar.
func (c *Client) Busy(ctx context.Context, q research.BusyQuery) ([]research.BusyTime, error) {
	var got struct {
		Busy []research.BusyTime `json:"busy"`
	}
	if err := c.busy.Post(ctx, q, &got); err != nil {
		return nil, err
	}
	return got.Busy, nil
}

// Keep implements research.Calendar.
func (c *Client) Keep(ctx context.Context, a research.AppointmentRequest) (string, error) {
	var got struct {
		ID string `json:"id"`
	}
	if err := c.keep.Post(ctx, a, &got); err != nil {
		return "", err
	}
	return got.ID, nil
}

// Kept implements research.Calendar.
func (c *Client) Kept(ctx context.Context, owner, key string) (string, bool, error) {
	var got struct {
		ID    string `json:"id"`
		Found bool   `json:"found"`
	}
	if err := c.lookup.Post(ctx, map[string]string{"owner": owner, "key": key}, &got); err != nil {
		return "", false, err
	}
	return got.ID, got.Found && got.ID != "", nil
}
