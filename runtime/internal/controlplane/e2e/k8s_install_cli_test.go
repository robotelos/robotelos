// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration && k8sinstall

package e2e_test

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/internal/repo"
)

// The address of the Keycloak that scripts/k8s-install.sh maps to the host.
const installIssuer = "http://keycloak.robotelos.localhost:8081/realms/robotelos"

var (
	consentAction = regexp.MustCompile(`<form[^>]*action="([^"]*consent[^"]*)"`)
	consentCode   = regexp.MustCompile(`name="code" value="([^"]+)"`)
)

// deviceToken does what `robotelos login` and the person at the browser do together: it starts the device
// authorization of the public client robotelos-cli, signs the development user in at the verification address,
// grants the access and collects the token.
func deviceToken(t *testing.T, username string) string {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second, Transport: &http.Transport{
		// *.localhost is the loopback address in a browser; Go's resolver does not promise that.
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err == nil && strings.HasSuffix(host, ".localhost") {
				address = net.JoinHostPort("127.0.0.1", port)
			}
			return dialer.DialContext(ctx, network, address)
		},
	}}
	send := func(method, target string, form url.Values) (*http.Response, []byte) {
		var body io.Reader = http.NoBody
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, err := http.NewRequestWithContext(t.Context(), method, target, body)
		if err != nil {
			t.Fatal(err)
		}
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, target, err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		return resp, raw
	}

	var device struct {
		DeviceCode string `json:"device_code"`
		Verify     string `json:"verification_uri_complete"`
		Interval   int    `json:"interval"`
	}
	resp, raw := send(http.MethodPost, installIssuer+"/protocol/openid-connect/auth/device",
		url.Values{"client_id": {"robotelos-cli"}, "scope": {"openid profile email"}})
	if err := json.Unmarshal(raw, &device); err != nil || device.DeviceCode == "" {
		t.Fatalf("device authorization: %d %.300s", resp.StatusCode, raw)
	}

	resp, page := send(http.MethodGet, device.Verify, nil)
	match := loginAction.FindSubmatch(page)
	if match == nil {
		t.Fatalf("the verification page (%s) has no login form: %.300s", resp.Request.URL, page)
	}
	resp, page = send(http.MethodPost, html.UnescapeString(string(match[1])),
		url.Values{"username": {username}, "password": {realmPassword(t, username)}, "credentialId": {""}})
	if consent := consentAction.FindSubmatch(page); consent != nil {
		form := url.Values{"accept": {"Yes"}}
		if code := consentCode.FindSubmatch(page); code != nil {
			form.Set("code", string(code[1]))
		}
		action, err := resp.Request.URL.Parse(html.UnescapeString(string(consent[1])))
		if err != nil {
			t.Fatal(err)
		}
		send(http.MethodPost, action.String(), form)
	}

	interval := time.Duration(max(device.Interval, 1)) * time.Second
	for range 6 {
		var token struct {
			AccessToken string `json:"access_token"`
			Error       string `json:"error"`
		}
		_, raw = send(http.MethodPost, installIssuer+"/protocol/openid-connect/token", url.Values{
			"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "client_id": {"robotelos-cli"}, "device_code": {device.DeviceCode},
		})
		if err := json.Unmarshal(raw, &token); err != nil {
			t.Fatalf("token: %v", err)
		}
		if token.AccessToken != "" {
			return token.AccessToken
		}
		if token.Error != "authorization_pending" && token.Error != "slow_down" {
			t.Fatalf("token: %s", token.Error)
		}
		time.Sleep(interval)
	}
	t.Fatal("the device authorization was not granted")
	return ""
}

func envOr(name, fallback string) string {
	if v := strings.TrimRight(os.Getenv(name), "/"); v != "" {
		return v
	}
	return fallback
}

// TestInstallCLIReachesTheControlAPIAndWritesACredential covers the two ways the CLI reaches an installation:
// the Control API over gRPC with TLS, and the web port where it writes a model's credential. It uses the CA
// file the install script wrote, so a certificate that does not name the host fails here.
func TestInstallCLIReachesTheControlAPIAndWritesACredential(t *testing.T) {
	ui := requireInstall(t)
	s := signIn(t, ui, "admin@robotelos.ai") // creates the account on a fresh installation
	var accounts struct {
		Accounts []struct {
			ID string `json:"id"`
		} `json:"accounts"`
	}
	s.must(http.MethodGet, "/api/v1/accounts", nil, &accounts)
	if len(accounts.Accounts) == 0 {
		t.Fatal("the signed-in user has no account")
	}
	account := accounts.Accounts[0].ID
	token := deviceToken(t, "admin@robotelos.ai")

	creds, err := credentials.NewClientTLSFromFile(envOr("ROBOTELOS_INSTALL_API_CA", repo.Path(t, ".k8s-install", "api-ca.crt")), "")
	if err != nil {
		t.Fatalf("the CA of the Control API: %v", err)
	}
	conn, err := grpc.NewClient(envOr("ROBOTELOS_INSTALL_API", "127.0.0.1:8444"), grpc.WithTransportCredentials(creds))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	client := controlplanev1.NewAccountsClient(conn)
	list, err := client.ListAccounts(metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token), &controlplanev1.ListAccountsRequest{})
	if err != nil {
		t.Fatalf("ListAccounts with the CLI's token: %v", err)
	}
	if len(list.GetAccounts()) == 0 {
		t.Fatal("the Control API lists no account for the signed-in user")
	}
	if _, err := client.ListAccounts(ctx, &controlplanev1.ListAccountsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a call without a token = %v, want Unauthenticated", err)
	}

	var model struct {
		ID string `json:"id"`
	}
	s.must(http.MethodPost, "/api/v1/accounts/"+url.PathEscape(account)+"/models", map[string]any{"spec": map[string]any{
		"name": "cli-" + strconv.FormatInt(time.Now().UnixNano(), 10), "provider": "openai", "provider_model_id": "gpt-4.1",
		"auth_strategy": "api_key", "credential": "dev-placeholder-not-a-real-key",
	}}, &model)

	target := envOr("ROBOTELOS_INSTALL_WEB", "http://127.0.0.1:8090") + "/api/v1/accounts/" + url.PathEscape(account) + "/credentials/models/" + url.PathEscape(model.ID)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, target, strings.NewReader("dev-placeholder-rotated"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "text/plain")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("write the credential on the web port: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("write the credential on the web port = %d %.300s", resp.StatusCode, raw)
	}
}
