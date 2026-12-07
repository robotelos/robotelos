//go:build devtools

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"errors"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/conversations/postgres"
)

// storeDelayEnv slows one operation of the conversation store on purpose, as
// "<view|update|create>=<duration>". Only a build with the tag devtools reads it.
const storeDelayEnv = "ROBOTELOS_DEVTOOLS_STORE_DELAY"

// maxStoreDelay is the longest wait the variable may ask for.
const maxStoreDelay = 10 * time.Second

func loadDevStore(getenv func(string) string) (devStore, error) {
	v := getenv(storeDelayEnv)
	if v == "" {
		return devStore{}, nil
	}
	operation, text, _ := strings.Cut(v, "=")
	d, err := time.ParseDuration(text)
	known := operation == "view" || operation == "update" || operation == "create"
	if !known || err != nil || d <= 0 || d > maxStoreDelay {
		return devStore{}, errors.New(storeDelayEnv + " must be <view|update|create>=<duration> with a duration above 0 and at most 10s, for example update=250ms")
	}
	return devStore{operation: operation, delay: d, options: []postgres.Option{postgres.WithOperationDelay(operation, d)}}, nil
}
