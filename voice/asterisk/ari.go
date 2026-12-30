// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package asterisk controls an assistant media leg in a pre-existing Asterisk
// bridge through ARI. The lab provisions the bridge and Stasis application.
package asterisk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var validID = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,79}$`)

type Client struct {
	base                *url.URL
	http                *http.Client
	user, password, app string
}

// New uses an operator-configured ARI endpoint, including its /ari prefix.
func New(endpoint, user, password, app string) (*Client, error) {
	base, err := url.Parse(endpoint)
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" ||
		(base.Scheme != "https" && (base.Scheme != "http" || !loopbackHost(base.Hostname()))) {
		return nil, errors.New("asterisk: invalid ARI endpoint; plain http is allowed only on loopback")
	}
	if user == "" || password == "" || !validID.MatchString(app) {
		return nil, errors.New("asterisk: ARI credentials and a valid Stasis app are required")
	}
	return &Client{
		base: base, user: user, password: password, app: app,
		http: &http.Client{
			Timeout:       5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// loopbackHost reports whether host names this machine, so ARI basic
// authentication sent over plain HTTP never leaves the host.
func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Unmap().IsLoopback()
}

// StatusError records an HTTP failure response. A timeout, server failure or
// connection error may occur after Asterisk applied the request. Look up the channel by
// its reserved identifier before deciding whether to retry.
type StatusError struct {
	Code int
}

func (e *StatusError) Error() string { return fmt.Sprintf("ARI returned HTTP %d", e.Code) }

// Create reserves a bidirectional fixed-PCMU External Media channel. The
// caller supplies a unique stable channel ID and a reachable bound RTP address.
// Create does not bridge the channel or authorize sending it any call media.
// A failed Create returns a *CreateError.
func (c *Client) Create(ctx context.Context, id string, destination netip.AddrPort) error {
	if !validID.MatchString(id) || !validPeer(destination) {
		return &CreateError{Err: errors.New("asterisk: invalid channel ID or RTP destination"), notCreated: true}
	}
	code, err := c.call(ctx, http.MethodPost, []string{"channels", "externalMedia"}, url.Values{
		"app": {c.app}, "channelId": {id}, "external_host": {destination.String()}, "format": {"ulaw"},
		"encapsulation": {"rtp"}, "transport": {"udp"}, "connection_type": {"client"}, "direction": {"both"},
	}, nil)
	if err != nil {
		return &CreateError{Err: err, notCreated: createRefused(code)}
	}
	return nil
}

// CreateError reports a failed Create. It wraps the underlying error, such as
// a *StatusError, and states whether the channel was definitely not created.
type CreateError struct {
	Err        error
	notCreated bool
}

func (e *CreateError) Error() string { return e.Err.Error() }
func (e *CreateError) Unwrap() error { return e.Err }

// NotCreated reports true only when no channel can exist: local validation
// refused the call before any request was sent, or ARI answered 400, 404 or
// 422. Everything else stays unknown: 409 means a channel with this ID exists,
// which with a server-generated ID is our own earlier create; timeouts, 5xx and
// transport errors may follow an applied create.
func (e *CreateError) NotCreated() bool { return e.notCreated }

// createRefused classifies the create response codes that leave no channel.
// UNVERIFIED: that Asterisk answers 400, 404 and 422 on externalMedia only
// before creating anything is an assumption from the ARI documentation, not
// yet checked against a live Asterisk.
func createRefused(code int) bool {
	switch code {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

func validPeer(peer netip.AddrPort) bool {
	addr := peer.Addr().Unmap()
	return peer.Port() > 0 && (addr.IsGlobalUnicast() || addr.IsLoopback())
}

// Exists checks the reserved identifier to resolve ambiguous create/delete
// outcomes. Successful existence alone does not establish bridge membership.
func (c *Client) Exists(ctx context.Context, id string) (bool, error) {
	if !validID.MatchString(id) {
		return false, errors.New("asterisk: invalid channel ID")
	}
	code, err := c.call(ctx, http.MethodGet, []string{"channels", id}, nil, nil)
	if code == http.StatusNotFound {
		return false, nil
	}
	return err == nil, err
}

// Peer reads the injection address of the External Media RTP channel.
func (c *Client) Peer(ctx context.Context, id string) (netip.AddrPort, error) {
	if !validID.MatchString(id) {
		return netip.AddrPort{}, errors.New("asterisk: invalid channel ID")
	}
	var address, port struct{ Value string }
	path := []string{"channels", id, "variable"}
	if _, err := c.call(ctx, http.MethodGet, path, url.Values{"variable": {"UNICASTRTP_LOCAL_ADDRESS"}}, &address); err != nil {
		return netip.AddrPort{}, err
	}
	if _, err := c.call(ctx, http.MethodGet, path, url.Values{"variable": {"UNICASTRTP_LOCAL_PORT"}}, &port); err != nil {
		return netip.AddrPort{}, err
	}
	ip, parseErr := netip.ParseAddr(address.Value)
	value, portErr := strconv.ParseUint(port.Value, 10, 16)
	peer := netip.AddrPortFrom(ip.Unmap(), uint16(value))
	if parseErr != nil || portErr != nil || !validPeer(peer) {
		return netip.AddrPort{}, errors.New("asterisk: invalid RTP peer in ARI response")
	}
	return peer, nil
}

// attachReady is how long a new channel may take to enter the application.
const attachReady = time.Second

// Attach adds the pre-created channel to the existing bridge. The caller must
// have authorized this exact call and completed any required announcement.
//
// Asterisk answers a create before the channel has entered the application. Until then it refuses the channel with 422 and bridges
// nothing, so Attach repeats the request after this answer only, for at most attachReady.
func (c *Client) Attach(ctx context.Context, bridge, id string) error {
	if !validID.MatchString(bridge) || !validID.MatchString(id) {
		return errors.New("asterisk: invalid bridge or channel ID")
	}
	for end := time.Now().Add(attachReady); ; {
		code, err := c.call(ctx, http.MethodPost, []string{"bridges", bridge, "addChannel"}, url.Values{"channel": {id}}, nil)
		if code != http.StatusUnprocessableEntity || time.Now().After(end) {
			return err
		}
		select {
		case <-time.After(20 * time.Millisecond):
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		}
	}
}

// CreateBridge makes a mixing bridge under an ID that the caller chooses.
func (c *Client) CreateBridge(ctx context.Context, id string) error {
	if !validID.MatchString(id) {
		return errors.New("asterisk: invalid bridge ID")
	}
	query := url.Values{"bridgeId": {id}, "type": {"mixing,proxy_media"}}
	if _, err := c.call(ctx, http.MethodPost, []string{"bridges"}, query, nil); err != nil {
		return fmt.Errorf("asterisk: create bridge: %w", err)
	}
	return nil
}

// DestroyBridge removes the bridge. An already absent bridge is success.
func (c *Client) DestroyBridge(ctx context.Context, id string) error {
	if !validID.MatchString(id) {
		return errors.New("asterisk: invalid bridge ID")
	}
	code, err := c.call(ctx, http.MethodDelete, []string{"bridges", id}, nil, nil)
	if code != http.StatusNotFound && err != nil {
		return fmt.Errorf("asterisk: destroy bridge: %w", err)
	}
	return nil
}

// Members returns the channels of everybody in the bridge. The list is complete, or there is an error.
func (c *Client) Members(ctx context.Context, bridge string) ([]string, error) {
	if !validID.MatchString(bridge) {
		return nil, errors.New("asterisk: invalid bridge ID")
	}
	var info struct{ Channels []string }
	if _, err := c.call(ctx, http.MethodGet, []string{"bridges", bridge}, nil, &info); err != nil {
		return nil, err
	}
	if info.Channels == nil {
		return nil, errors.New("asterisk: the ARI response does not say who is in the bridge")
	}
	return info.Channels, nil
}

// listLimit bounds the answer of [Client.List], which names every channel on the server.
const listLimit = 8 << 20

// List returns the IDs of all channels on the server whose ID starts with prefix. The list is complete, or there is an error. The
// answer of Asterisk also holds the callers of people, with their phone numbers: only the ID is read, and nothing else is kept.
func (c *Client) List(ctx context.Context, prefix string) ([]string, error) {
	if !validID.MatchString(prefix) {
		return nil, errors.New("asterisk: invalid channel prefix")
	}
	var channels []struct {
		ID *string `json:"id"`
	}
	if _, err := c.callUpTo(ctx, http.MethodGet, []string{"channels"}, nil, &channels, listLimit); err != nil {
		return nil, err
	}
	if channels == nil {
		return nil, errors.New("asterisk: the ARI response does not list the channels")
	}
	found := []string{}
	for _, channel := range channels {
		if channel.ID == nil {
			return nil, errors.New("asterisk: the ARI response lists a channel without its ID")
		}
		if strings.HasPrefix(*channel.ID, prefix) {
			found = append(found, *channel.ID)
		}
	}
	return found, nil
}

// Attached reports whether the reserved channel belongs to the given bridge.
func (c *Client) Attached(ctx context.Context, bridge, id string) (bool, error) {
	if !validID.MatchString(id) {
		return false, errors.New("asterisk: invalid channel ID")
	}
	members, err := c.Members(ctx, bridge)
	return slices.Contains(members, id), err
}

// Remove hangs up the assistant channel and leaves the human bridge in place.
// An already absent channel is success.
func (c *Client) Remove(ctx context.Context, id string) error {
	if !validID.MatchString(id) {
		return errors.New("asterisk: invalid channel ID")
	}
	code, err := c.call(ctx, http.MethodDelete, []string{"channels", id}, nil, nil)
	if code == http.StatusNotFound {
		return nil
	}
	return err
}

// ErrNoSound says that Asterisk has no sound of the name that was asked for.
var ErrNoSound = errors.New("asterisk: no such sound")

// Sound is a sound file of the media index of Asterisk.
type Sound struct {
	Formats []SoundFormat `json:"formats"`
}

// SoundFormat is one variant of a sound.
type SoundFormat struct {
	Language string `json:"language"`
}

// Sound returns the variants of a sound, or ErrNoSound when there is none of that name.
func (c *Client) Sound(ctx context.Context, id string) (Sound, error) {
	if !validID.MatchString(id) {
		return Sound{}, errors.New("asterisk: invalid sound ID")
	}
	var sound Sound
	code, err := c.call(ctx, http.MethodGet, []string{"sounds", id}, nil, &sound)
	if code == http.StatusNotFound {
		return Sound{}, ErrNoSound
	}
	if err != nil {
		return Sound{}, fmt.Errorf("asterisk: read sound: %w", err)
	}
	return sound, nil
}

// Subscribe sends the events of a source, such as "bridge:<id>", to the Stasis application of the client. Without it the
// application hears of a bridge only while one of its channels is in it.
func (c *Client) Subscribe(ctx context.Context, source string) error {
	kind, id, ok := strings.Cut(source, ":")
	if !ok || !validID.MatchString(kind) || !validID.MatchString(id) {
		return errors.New("asterisk: invalid event source")
	}
	query := url.Values{"eventSource": {source}}
	if _, err := c.call(ctx, http.MethodPost, []string{"applications", c.app, "subscription"}, query, nil); err != nil {
		return fmt.Errorf("asterisk: subscribe: %w", err)
	}
	return nil
}

// PlayToBridge starts to play media into the bridge, under a playback ID that the caller chooses. The end is reported by a
// PlaybackFinished event.
func (c *Client) PlayToBridge(ctx context.Context, bridge, playbackID, media, language string) error {
	if !validID.MatchString(bridge) || !validID.MatchString(playbackID) {
		return errors.New("asterisk: invalid bridge or playback ID")
	}
	query := url.Values{"media": {media}, "lang": {language}}
	if _, err := c.call(ctx, http.MethodPost, []string{"bridges", bridge, "play", playbackID}, query, nil); err != nil {
		return fmt.Errorf("asterisk: play into the bridge: %w", err)
	}
	return nil
}

// StopPlayback stops a playback. An already absent playback is success.
func (c *Client) StopPlayback(ctx context.Context, id string) error {
	if !validID.MatchString(id) {
		return errors.New("asterisk: invalid playback ID")
	}
	code, err := c.call(ctx, http.MethodDelete, []string{"playbacks", id}, nil, nil)
	if code != http.StatusNotFound && err != nil {
		return fmt.Errorf("asterisk: stop playback: %w", err)
	}
	return nil
}

func (c *Client) call(ctx context.Context, method string, path []string, query url.Values, out any) (int, error) {
	return c.callUpTo(ctx, method, path, query, out, 64<<10)
}

// withoutURL drops the *url.Error that net/http puts around a failure. It repeats the whole URL, and a caller logs the error: the URL
// is not for a log. What it wrapped stays, with the host and port that the network error names, so errors.Is for a canceled context or
// a deadline still works.
func withoutURL(err error) error {
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		return urlErr.Err
	}
	return err
}

// callUpTo reads at most limit bytes of the answer. A longer one is an error.
func (c *Client) callUpTo(ctx context.Context, method string, path []string, query url.Values, out any, limit int64) (int, error) {
	uri := c.base.JoinPath(path...)
	uri.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, uri.String(), http.NoBody)
	if err != nil {
		return 0, fmt.Errorf("asterisk: create ARI request: %w", withoutURL(err))
	}
	req.SetBasicAuth(c.user, c.password)
	res, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("asterisk: %s ARI request: %w", method, withoutURL(err))
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return res.StatusCode, &StatusError{Code: res.StatusCode}
	}
	body := io.LimitReader(res.Body, limit)
	if out == nil {
		_, err = io.Copy(io.Discard, body)
	} else {
		err = json.NewDecoder(body).Decode(out)
	}
	if err != nil {
		return res.StatusCode, fmt.Errorf("asterisk: read ARI response: %w", err)
	}
	return res.StatusCode, nil
}
