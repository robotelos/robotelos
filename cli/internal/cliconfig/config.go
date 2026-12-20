// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package cliconfig reads and writes the operator's list of Robotelos instances, in
// the shape of a kubeconfig: contexts point at a cluster (the server) and a user
// (the credentials), and one context is current. The file lives at ~/.robotelos/config,
// or at the path in ROBOTELOS_CONFIG.
//
// Credentials are never stored inline. A user names a token file or an environment
// variable, and the token is read when it is needed, so the config file can be
// shared or inspected without leaking secrets.
package cliconfig

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// File is the config file.
type File struct {
	CurrentContext string         `yaml:"current-context,omitempty"`
	Contexts       []NamedContext `yaml:"contexts,omitempty"`
	Clusters       []NamedCluster `yaml:"clusters,omitempty"`
	Users          []NamedUser    `yaml:"users,omitempty"`
}

// NamedContext binds a cluster and a user under one name.
type NamedContext struct {
	Name    string  `yaml:"name"`
	Context Binding `yaml:"context"`
}

// Binding names the cluster and user of a context.
type Binding struct {
	Cluster string `yaml:"cluster"`
	User    string `yaml:"user"`
	// Project is the Robotelos project (team account) the context runs in. Optional.
	Project string `yaml:"project,omitempty"`
}

// NamedCluster is a Robotelos instance: the address of its protocol server.
type NamedCluster struct {
	Name    string  `yaml:"name"`
	Cluster Cluster `yaml:"cluster"`
}

// DefaultClientID is the public OIDC client the CLI signs in with.
const DefaultClientID = "robotelos-cli"

// ErrUsesLogin means the context signs in with `robotelos login`: its credentials are in the OS keychain, not a file or variable.
var ErrUsesLogin = errors.New("this context signs in with robotelos login")

// Cluster holds the addresses of one Robotelos instance.
// Server is the conversation protocol server, for example https://robotelos.example.com or 127.0.0.1:8788.
// API is the Control API (gRPC) address, and Issuer, ClientID and CAFile say how to sign in to it.
type Cluster struct {
	Server string `yaml:"server,omitempty"`
	API    string `yaml:"api,omitempty"`
	// Web is the address of the accounts server over HTTP (https://robotelos.example.com): where a credential is written
	// to the intake, which the gRPC address of the Control API does not serve.
	Web      string `yaml:"web,omitempty"`
	Issuer   string `yaml:"issuer,omitempty"`
	ClientID string `yaml:"client-id,omitempty"`
	CAFile   string `yaml:"ca-file,omitempty"`
}

// NamedUser holds how to find the credentials for an instance.
type NamedUser struct {
	Name string `yaml:"name"`
	User User   `yaml:"user"`
}

// User names where the token lives. Set exactly one of the two fields.
type User struct {
	// TokenFile is a file that contains the bearer token.
	TokenFile string `yaml:"token-file,omitempty"`
	// TokenEnv is the name of an environment variable that holds the token.
	TokenEnv string `yaml:"token-env,omitempty"`
	// Login means the credentials come from `robotelos login` and live in the OS keychain.
	Login bool `yaml:"login,omitempty"`
}

// Resolved is the context a command runs against.
type Resolved struct {
	Name     string
	Server   string
	API      string
	Web      string
	Issuer   string
	ClientID string
	CAFile   string
	Login    bool
	Project  string
	user     User
}

// ErrNoContext means no context was selected: neither a flag, ROBOTELOS_CONTEXT nor current-context.
var ErrNoContext = errors.New("no context selected; use `robotelos context use NAME` or --context NAME")

// DefaultPath is ROBOTELOS_CONFIG when set, otherwise ~/.robotelos/config.
func DefaultPath(getenv func(string) string) (string, error) {
	if p := strings.TrimSpace(getenv("ROBOTELOS_CONFIG")); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home directory for the config file: %w", err)
	}
	return filepath.Join(home, ".robotelos", "config"), nil
}

// Load reads the file. A missing file is an empty configuration, not an error.
func Load(path string) (File, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return File{}, nil
	}
	if err != nil {
		return File{}, fmt.Errorf("read %s: %w", path, err)
	}
	var f File
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return File{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return f, nil
}

// Save writes the file atomically with owner-only permissions, so a crash never leaves a half-written config.
func Save(path string, f File) error {
	raw, err := yaml.Marshal(f)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return fmt.Errorf("protect config: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// Resolve picks the context: the explicit name if given, else ROBOTELOS_CONTEXT, else
// current-context. A named context that does not exist is an error, never a silent
// fall-back to the current one, because that would run a command against the wrong instance.
func (f File) Resolve(explicit string, getenv func(string) string) (Resolved, error) {
	name := strings.TrimSpace(explicit)
	if name == "" {
		name = strings.TrimSpace(getenv("ROBOTELOS_CONTEXT"))
	}
	if name == "" {
		name = f.CurrentContext
	}
	if name == "" {
		return Resolved{}, ErrNoContext
	}
	nc, ok := f.Context(name)
	if !ok {
		return Resolved{}, fmt.Errorf("no context named %q%s", name, f.knownSuffix())
	}
	cluster, ok := f.cluster(nc.Context.Cluster)
	if !ok || (cluster.Server == "" && cluster.API == "") {
		return Resolved{}, fmt.Errorf("context %q refers to cluster %q, which is not defined", name, nc.Context.Cluster)
	}
	user, ok := f.user(nc.Context.User)
	if !ok {
		return Resolved{}, fmt.Errorf("context %q refers to user %q, which is not defined", name, nc.Context.User)
	}
	clientID := cluster.ClientID
	if clientID == "" {
		clientID = DefaultClientID
	}
	return Resolved{
		Name: name, Server: cluster.Server, API: cluster.API, Web: cluster.Web, Issuer: cluster.Issuer, ClientID: clientID, CAFile: cluster.CAFile,
		Login: user.Login, Project: nc.Context.Project, user: user,
	}, nil
}

// Token reads the credential of a resolved context. It is read on every call, so a rotated token file takes effect at once.
func (r Resolved) Token(getenv func(string) string) (string, error) {
	switch {
	case r.user.Login:
		return "", ErrUsesLogin
	case r.user.TokenFile != "" && r.user.TokenEnv != "":
		return "", fmt.Errorf("context %q: set token-file or token-env, not both", r.Name)
	case r.user.TokenFile != "":
		raw, err := os.ReadFile(r.user.TokenFile)
		if err != nil {
			return "", fmt.Errorf("context %q: read token file: %w", r.Name, err)
		}
		token := strings.TrimSpace(string(raw))
		if token == "" {
			return "", fmt.Errorf("context %q: token file %s is empty", r.Name, r.user.TokenFile)
		}
		return token, nil
	case r.user.TokenEnv != "":
		token := strings.TrimSpace(getenv(r.user.TokenEnv))
		if token == "" {
			return "", fmt.Errorf("context %q: environment variable %s is empty or unset", r.Name, r.user.TokenEnv)
		}
		return token, nil
	default:
		return "", fmt.Errorf("context %q has no credentials; set --token-file or --token-env", r.Name)
	}
}

// SetContext adds or replaces a context, with its cluster and user, and leaves the current context alone.
// The cluster and user are named after the context, so one instance is one context.
func (f *File) SetContext(name string, cluster Cluster, user User, project string) error {
	if err := validName(name); err != nil {
		return err
	}
	if cluster.Server == "" && cluster.API == "" {
		return errors.New("a server address or a Control API address is required")
	}
	if cluster.Web != "" {
		if u, err := url.Parse(cluster.Web); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return errors.New("the web address is the accounts server's http or https address, for example https://robotelos.example.com")
		}
	}
	credentials := 0
	for _, set := range []bool{user.TokenFile != "", user.TokenEnv != "", user.Login} {
		if set {
			credentials++
		}
	}
	if credentials != 1 {
		return errors.New("set exactly one of a token file, a token environment variable or login")
	}
	if user.Login && (cluster.API == "" || cluster.Issuer == "") {
		return errors.New("login needs the Control API address and the OIDC issuer")
	}
	f.upsertCluster(NamedCluster{Name: name, Cluster: cluster})
	f.upsertUser(NamedUser{Name: name, User: user})
	f.upsertContext(NamedContext{Name: name, Context: Binding{Cluster: name, User: name, Project: project}})
	return nil
}

// UseContext makes an existing context current.
func (f *File) UseContext(name string) error {
	if _, ok := f.Context(name); !ok {
		return fmt.Errorf("no context named %q%s", name, f.knownSuffix())
	}
	f.CurrentContext = name
	return nil
}

// DeleteContext removes a context and, when nothing else uses them, its cluster and user.
// It clears current-context if that pointed at the removed context.
func (f *File) DeleteContext(name string) error {
	nc, ok := f.Context(name)
	if !ok {
		return fmt.Errorf("no context named %q%s", name, f.knownSuffix())
	}
	f.Contexts = removeContext(f.Contexts, name)
	if !f.clusterUsed(nc.Context.Cluster) {
		f.Clusters = removeCluster(f.Clusters, nc.Context.Cluster)
	}
	if !f.userUsed(nc.Context.User) {
		f.Users = removeUser(f.Users, nc.Context.User)
	}
	if f.CurrentContext == name {
		f.CurrentContext = ""
	}
	return nil
}

// ContextNames returns the context names in alphabetical order.
func (f File) ContextNames() []string {
	names := make([]string, 0, len(f.Contexts))
	for _, c := range f.Contexts {
		names = append(names, c.Name)
	}
	sort.Strings(names)
	return names
}

func validName(name string) error {
	if strings.TrimSpace(name) == "" || strings.ContainsAny(name, " \t\n/") {
		return fmt.Errorf("context name %q must be non-empty and contain no spaces or slashes", name)
	}
	return nil
}

func (f File) knownSuffix() string {
	names := f.ContextNames()
	if len(names) == 0 {
		return " (the config file has no contexts)"
	}
	return fmt.Sprintf(" (known contexts: %s)", strings.Join(names, ", "))
}

func (f File) Context(name string) (NamedContext, bool) {
	for _, c := range f.Contexts {
		if c.Name == name {
			return c, true
		}
	}
	return NamedContext{}, false
}

func (f File) cluster(name string) (Cluster, bool) {
	for _, c := range f.Clusters {
		if c.Name == name {
			return c.Cluster, true
		}
	}
	return Cluster{}, false
}

func (f File) user(name string) (User, bool) {
	for _, u := range f.Users {
		if u.Name == name {
			return u.User, true
		}
	}
	return User{}, false
}

func (f *File) upsertContext(n NamedContext) {
	f.Contexts = removeContext(f.Contexts, n.Name)
	f.Contexts = append(f.Contexts, n)
}

func (f *File) upsertCluster(n NamedCluster) {
	f.Clusters = removeCluster(f.Clusters, n.Name)
	f.Clusters = append(f.Clusters, n)
}

func (f *File) upsertUser(n NamedUser) {
	f.Users = removeUser(f.Users, n.Name)
	f.Users = append(f.Users, n)
}

func (f File) clusterUsed(name string) bool {
	for _, c := range f.Contexts {
		if c.Context.Cluster == name {
			return true
		}
	}
	return false
}

func (f File) userUsed(name string) bool {
	for _, c := range f.Contexts {
		if c.Context.User == name {
			return true
		}
	}
	return false
}

func removeContext(list []NamedContext, name string) []NamedContext {
	out := list[:0]
	for _, c := range list {
		if c.Name != name {
			out = append(out, c)
		}
	}
	return out
}

func removeCluster(list []NamedCluster, name string) []NamedCluster {
	out := list[:0]
	for _, c := range list {
		if c.Name != name {
			out = append(out, c)
		}
	}
	return out
}

func removeUser(list []NamedUser, name string) []NamedUser {
	out := list[:0]
	for _, u := range list {
		if u.Name != name {
			out = append(out, u)
		}
	}
	return out
}

// ServerOf returns the server address of the named context, or "" when it cannot be found.
func (f File) ServerOf(contextName string) string {
	nc, ok := f.Context(contextName)
	if !ok {
		return ""
	}
	cluster, _ := f.cluster(nc.Context.Cluster)
	return cluster.Server
}

// AddressOf is what to show for a context: its protocol server, or the Control
// API address of a context that has none.
func (f File) AddressOf(contextName string) string {
	nc, ok := f.Context(contextName)
	if !ok {
		return ""
	}
	cluster, _ := f.cluster(nc.Context.Cluster)
	if cluster.Server != "" {
		return cluster.Server
	}
	return cluster.API
}
