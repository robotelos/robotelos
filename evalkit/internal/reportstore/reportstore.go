// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package reportstore keeps the reports of the end to end runs (robotelos-e2e) so that a run can be
// compared with an earlier one. A report is kept under a key of suite, profile and channel, as the
// bytes the runner wrote, and is never changed afterwards. The memory store serves tests, the file
// store serves the repository and local runs; an object store for AWS and the Control API follow
// behind the same interface, and every store passes reportstoretest.
package reportstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	// ErrNotFound: no report has this id, or the key has none.
	ErrNotFound = errors.New("reportstore: not found")
	// ErrBadKey: a key or an id that is not well formed (and could name a path outside the store).
	ErrBadKey = errors.New("reportstore: bad key")
	// ErrEmpty: a report of no bytes.
	ErrEmpty = errors.New("reportstore: empty report")
	// ErrCorrupt: what is stored is not what was put.
	ErrCorrupt = errors.New("reportstore: stored report does not match its hash")
)

// Key says which runs a report belongs to: a suite (the catalog tier or a name), a profile
// (verbatim, local, cloud) and a channel (text, voice, widget). Reports of different profiles are
// never compared as one.
type Key struct {
	Suite   string
	Profile string
	Channel string
}

var part = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// Validate reports whether the key can be used.
func (k Key) Validate() error {
	for name, v := range map[string]string{"suite": k.Suite, "profile": k.Profile, "channel": k.Channel} {
		if !part.MatchString(v) {
			return fmt.Errorf("%w: %s %q is not lower-case letters, digits, dot, dash or underscore", ErrBadKey, name, v)
		}
	}
	return nil
}

func (k Key) prefix() string { return k.Suite + "/" + k.Profile + "/" + k.Channel + "/" }

// Meta describes a stored report.
type Meta struct {
	ID     string // suite/profile/channel/<time>-<hash>.json: the same in every store
	Key    Key
	At     time.Time // when it was put, by the store's clock, UTC
	SHA256 string    // of the bytes, hex
	Size   int
}

// Store keeps reports. Put never overwrites a different report: the id holds the time and the hash
// of the bytes, so the same bytes at the same moment are one report and anything else is another.
type Store interface {
	// Put keeps a report. It returns ErrBadKey or ErrEmpty without storing anything.
	Put(ctx context.Context, k Key, report []byte) (Meta, error)
	// Get returns a report by id. It returns ErrNotFound, ErrBadKey, or ErrCorrupt when the stored
	// bytes do not match the hash in the id.
	Get(ctx context.Context, id string) ([]byte, Meta, error)
	// List returns the reports of a key, newest first.
	List(ctx context.Context, k Key) ([]Meta, error)
	// Latest returns the newest report of a key, or ErrNotFound.
	Latest(ctx context.Context, k Key) (Meta, []byte, error)
}

const stampLayout = "20060102T150405.000000000Z"

var idName = regexp.MustCompile(`^(\d{8}T\d{6}\.\d{9}Z)-([0-9a-f]{16})\.json$`)

// newID is the id of a report: the key, the moment and the first 16 hex digits of the hash.
func newID(k Key, at time.Time, sum string) string {
	return k.prefix() + at.UTC().Format(stampLayout) + "-" + sum[:16] + ".json"
}

// parseID takes an id apart and checks that it is well formed.
func parseID(id string) (Key, time.Time, string, error) {
	segs := strings.Split(id, "/")
	if len(segs) != 4 {
		return Key{}, time.Time{}, "", fmt.Errorf("%w: %q", ErrBadKey, id)
	}
	k := Key{Suite: segs[0], Profile: segs[1], Channel: segs[2]}
	if err := k.Validate(); err != nil {
		return Key{}, time.Time{}, "", err
	}
	m := idName.FindStringSubmatch(segs[3])
	if m == nil {
		return Key{}, time.Time{}, "", fmt.Errorf("%w: %q", ErrBadKey, id)
	}
	at, err := time.Parse(stampLayout, m[1])
	if err != nil {
		return Key{}, time.Time{}, "", fmt.Errorf("%w: %q: %w", ErrBadKey, id, err)
	}
	return k, at.UTC(), m[2], nil
}

func hashOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// check builds the Meta of stored bytes and verifies them against the hash in the id.
func check(id string, body []byte) (Meta, error) {
	k, at, short, err := parseID(id)
	if err != nil {
		return Meta{}, err
	}
	sum := hashOf(body)
	if sum[:16] != short {
		return Meta{}, fmt.Errorf("%w: %s", ErrCorrupt, id)
	}
	return Meta{ID: id, Key: k, At: at, SHA256: sum, Size: len(body)}, nil
}

// prepare validates a put and returns its id and Meta.
func prepare(k Key, report []byte, now func() time.Time) (Meta, error) {
	if err := k.Validate(); err != nil {
		return Meta{}, err
	}
	if len(report) == 0 {
		return Meta{}, ErrEmpty
	}
	sum := hashOf(report)
	// The id keeps the moment at nanosecond resolution, which is what it can name.
	at := now().UTC().Truncate(time.Nanosecond)
	return check(newID(k, at, sum), report)
}
