// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"
)

var validLanguage = regexp.MustCompile(`^[a-z]{2,3}(_[A-Za-z]{2,4})?$`)

// stopLimit bounds the request that stops a notice. It runs also when the context of Give has ended.
const stopLimit = 5 * time.Second

// BridgeNotice is a voice.Notice that Asterisk plays into a bridge, from a sound file that the operator has installed for each
// language. It leaves no channel of its own behind.
//
// The language of the sound is checked exactly before the playback, because Asterisk falls back to another language by itself
// and still reports "done". There is no fallback here. Known limits: a file removed between the check and the playback can
// make Asterisk fall back, and that cannot be told apart; Asterisk reports "done" also for a playback that somebody with the
// ARI login stopped.
type BridgeNotice struct {
	client    *Client
	bridge    string
	playbacks *Playbacks
	sound     string
	limit     time.Duration
}

// NewBridgeNotice returns a notice for one bridge. playbacks is fed by the reader of the event stream of the client's
// application. sound is the name of the sound in Asterisk, and limit is how long the longest notice may take, with a margin.
func NewBridgeNotice(client *Client, bridge string, playbacks *Playbacks, sound string, limit time.Duration) (*BridgeNotice, error) {
	if client == nil || playbacks == nil || !validID.MatchString(bridge) || !validID.MatchString(sound) || limit <= 0 {
		return nil, errors.New("asterisk: a notice needs a client, a bridge, the playbacks, a sound and a limit above zero")
	}
	return &BridgeNotice{client: client, bridge: bridge, playbacks: playbacks, sound: sound, limit: limit}, nil
}

// Give implements voice.Notice. Every way out without "done" stops the playback, except a playback that reports "failed".
func (n *BridgeNotice) Give(ctx context.Context, language string) error {
	if !validLanguage.MatchString(language) {
		return fmt.Errorf("asterisk: %q is no language of a notice", language)
	}
	sound, err := n.client.Sound(ctx, n.sound)
	if err != nil && !errors.Is(err, ErrNoSound) {
		return fmt.Errorf("asterisk: look up the notice: %w", err)
	}
	if !slices.ContainsFunc(sound.Formats, func(f SoundFormat) bool { return f.Language == language }) {
		return fmt.Errorf("asterisk: no notice in language %q: %w", language, ErrNoSound)
	}
	if err := n.client.Subscribe(ctx, "bridge:"+n.bridge); err != nil {
		return fmt.Errorf("asterisk: listen for the end of the notice: %w", err)
	}
	id := "notice-" + rand.Text()
	finished, done := n.playbacks.Expect(id)
	defer done()
	if err := n.client.PlayToBridge(ctx, n.bridge, id, "sound:"+n.sound, language); err != nil {
		// Without an answer the playback may run. A refusal leaves none, and then there is nothing to stop.
		return errors.Join(fmt.Errorf("asterisk: play the notice: %w", err), n.stopQuietly(ctx, id))
	}
	timer := time.NewTimer(n.limit)
	defer timer.Stop()
	select {
	case state, ok := <-finished:
		switch {
		case !ok:
			err = fmt.Errorf("asterisk: the events ended before the notice finished: %w", n.playbacks.cause())
		case state == "done":
			return nil
		case state == "failed":
			return errors.New("asterisk: the playback of the notice failed")
		default:
			err = fmt.Errorf("asterisk: the notice finished as %q", state)
		}
	case <-timer.C:
		err = fmt.Errorf("asterisk: the notice did not finish within the limit of %v", n.limit)
	case <-ctx.Done():
		err = fmt.Errorf("asterisk: the notice was not finished: %w", ctx.Err())
	}
	return errors.Join(err, n.stopQuietly(ctx, id))
}

// stopQuietly stops the playback, also when ctx has ended.
func (n *BridgeNotice) stopQuietly(ctx context.Context, id string) error {
	stopping, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopLimit)
	defer cancel()
	if err := n.client.StopPlayback(stopping, id); err != nil {
		return fmt.Errorf("asterisk: stop the notice: %w", err)
	}
	return nil
}
