// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/platform/netaddr"
)

// intakeClient writes a credential value to the credential intake of the accounts server (internal/controlplane/secretintake):
// the one place a value is accepted. It speaks HTTP with the bearer token of the context, over TLS unless the server is on
// this machine, and never prints, logs or returns the value.
type intakeClient struct {
	session *session
	http    *http.Client
}

func newIntakeClient(s *session) *intakeClient {
	return &intakeClient{session: s, http: &http.Client{}}
}

func (c *intakeClient) base() (*url.URL, error) {
	r := c.session.resolved
	if r.Web == "" {
		return nil, fmt.Errorf("context %q has no web address, which is where the credential intake is; set one with `robotelos context set %s ... --web https://HOST`", r.Name, r.Name)
	}
	u, err := url.Parse(r.Web)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("context %q: the web address %q is not an http or https address", r.Name, r.Web)
	}
	// The token travels with the value: cleartext is for the local machine only.
	if u.Scheme == "http" {
		loopback, err := netaddr.IsLoopback(net.JoinHostPort(u.Hostname(), "80"))
		if err != nil || !loopback {
			return nil, fmt.Errorf("context %q: the web address %q is not on this machine and not https: the token and the credential would travel in the clear; use an https address with --web", r.Name, r.Web)
		}
	}
	return u, nil
}

func (c *intakeClient) client() (*http.Client, error) {
	if c.session.resolved.CAFile == "" {
		return c.http, nil
	}
	pem, err := os.ReadFile(c.session.resolved.CAFile)
	if err != nil {
		return nil, fmt.Errorf("read the CA certificate: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("the CA certificate %s holds no certificate", c.session.resolved.CAFile)
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}}}, nil
}

// do sends one request. On a refusal it returns the intake's own reason, which never contains a value.
func (c *intakeClient) do(ctx context.Context, method, account, ref string, value []byte) error {
	base, err := c.base()
	if err != nil {
		return err
	}
	client, err := c.client()
	if err != nil {
		return err
	}
	token, err := c.session.source.Token()
	if err != nil {
		return fmt.Errorf("obtain an access token: %w", err)
	}
	target := base.JoinPath("api", "v1", "accounts", account, "credentials", strings.TrimPrefix(ref, "secret://"))
	req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(value))
	if err != nil {
		return fmt.Errorf("build the request: %w", err)
	}
	req.Header.Set("Authorization", token.Type()+" "+token.AccessToken)
	req.Header.Set("Content-Type", "text/plain")
	resp, err := client.Do(req)
	if err != nil {
		// The error of the HTTP client names the address and never the body.
		return fmt.Errorf("reach the credential intake at %s: %w", base.Host, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 == 2 {
		return nil
	}
	var reason struct {
		Error string `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if json.Unmarshal(raw, &reason) != nil || reason.Error == "" {
		reason.Error = http.StatusText(resp.StatusCode)
	}
	return errors.New("the credential intake refused the request (" + http.StatusText(resp.StatusCode) + "): " + reason.Error)
}

// Put stores the value at the reference, replacing the one a rotation replaces.
func (c *intakeClient) Put(ctx context.Context, account, ref string, value []byte) error {
	return c.do(ctx, http.MethodPut, account, ref, value)
}

// Delete removes the value.
func (c *intakeClient) Delete(ctx context.Context, account, ref string) error {
	return c.do(ctx, http.MethodDelete, account, ref, nil)
}
