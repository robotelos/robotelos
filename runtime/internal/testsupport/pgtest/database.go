//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgtest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"testing"
	"time"
)

// templateSchema is the schema the template database is migrated in, and so the schema
// of every clone. It must not be named like a login role ("robotelos_test" in the
// container): the default search_path starts with "$user".
const templateSchema = "robotelos_tmpl"

// tmplDB is a migrated database that NewDatabase clones.
type tmplDB struct {
	base string // the server's URL it was created through, used to drop it
	name string
}

// NewDatabase is NewSchema in a database of its own: a clone (CREATE DATABASE ...
// TEMPLATE) of a database that was migrated once for this test binary and this
// migrationsDir. A clone takes a fraction of the time of applying every migration.
// Schema.Name is the same in every clone. The clone is dropped when the test ends,
// the template when the tests of the binary end; that needs Run in TestMain. The
// user of base needs the right to create databases (the container's user is a superuser).
func NewDatabase(t testing.TB, base, migrationsDir string) Schema {
	t.Helper()
	return shared.newDatabase(t, base, migrationsDir)
}

func (s *server) newDatabase(t testing.TB, base, migrationsDir string) Schema {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tmpl, err := s.template(ctx, base, migrationsDir)
	if err != nil {
		t.Fatal(err)
	}
	name := randomName(t)
	root, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	// Registered before any pool of the test opens, so it runs after their cleanups; FORCE
	// ends sessions that a test left open.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := root.ExecContext(ctx, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`); err != nil {
			t.Errorf("drop test database %s: %v", name, err)
		}
		_ = root.Close()
	})
	// A template must have no other session while it is copied: one copy at a time.
	s.tmplMu.Lock()
	_, err = root.ExecContext(ctx, `CREATE DATABASE `+name+` TEMPLATE `+tmpl)
	s.tmplMu.Unlock()
	if err != nil {
		t.Fatalf("create test database from the template: %v", err)
	}
	u, err := inDatabase(base, name)
	if err != nil {
		t.Fatal(err)
	}
	return schemaURLs(t, u, templateSchema)
}

// template returns the template database for migrationsDir, and makes it on the first call.
func (s *server) template(ctx context.Context, base, migrationsDir string) (string, error) {
	s.mu.Lock()
	serving := s.serving
	s.mu.Unlock()
	if !serving {
		return "", errors.New("pgtest.NewDatabase needs pgtest.Run in TestMain, which drops the template database after the tests")
	}
	s.tmplMu.Lock()
	defer s.tmplMu.Unlock()
	key := base + "\x00" + filepath.Clean(migrationsDir)
	if tmpl, ok := s.templates[key]; ok {
		return tmpl.name, nil
	}
	h, err := randomHex()
	if err != nil {
		return "", err
	}
	tmpl := &tmplDB{base: base, name: "tmpl_" + h}
	if err := createTemplate(ctx, tmpl, migrationsDir); err != nil {
		return "", errors.Join(err, dropDatabase(tmpl.base, tmpl.name))
	}
	if s.templates == nil {
		s.templates = map[string]*tmplDB{}
	}
	s.templates[key] = tmpl
	return tmpl.name, nil
}

// createTemplate creates the database, migrates it in templateSchema and closes every
// connection to it, so that it can be copied.
func createTemplate(ctx context.Context, tmpl *tmplDB, migrationsDir string) error {
	root, err := sql.Open("pgx", tmpl.base)
	if err != nil {
		return fmt.Errorf("open the test server: %w", err)
	}
	defer func() { _ = root.Close() }()
	if _, err := root.ExecContext(ctx, `CREATE DATABASE `+tmpl.name); err != nil {
		return fmt.Errorf("create the template database: %w", err)
	}
	u, err := inDatabase(tmpl.base, tmpl.name)
	if err != nil {
		return err
	}
	db, err := sql.Open("pgx", u)
	if err != nil {
		return fmt.Errorf("open the template database: %w", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, `CREATE SCHEMA `+templateSchema); err != nil {
		return fmt.Errorf("create the template schema: %w", err)
	}
	q, err := withParams(u, "search_path", templateSchema)
	if err != nil {
		return err
	}
	mdb, err := sql.Open("pgx", q)
	if err != nil {
		return fmt.Errorf("open the template schema: %w", err)
	}
	defer func() { _ = mdb.Close() }()
	mdb.SetMaxOpenConns(2)
	if err := applyMigrations(ctx, mdb, migrationsDir); err != nil {
		return fmt.Errorf("migrate the template database: %w", err)
	}
	return nil
}

// dropTemplates drops every template database; serve calls it after the tests.
func (s *server) dropTemplates() error {
	s.tmplMu.Lock()
	defer s.tmplMu.Unlock()
	var errs []error
	for key, tmpl := range s.templates {
		errs = append(errs, dropDatabase(tmpl.base, tmpl.name))
		delete(s.templates, key)
	}
	return errors.Join(errs...)
}

func dropDatabase(base, name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	root, err := sql.Open("pgx", base)
	if err != nil {
		return fmt.Errorf("drop database %s: %w", name, err)
	}
	defer func() { _ = root.Close() }()
	if _, err := root.ExecContext(ctx, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`); err != nil {
		return fmt.Errorf("drop database %s: %w", name, err)
	}
	return nil
}

// inDatabase is base with its database replaced by name.
func inDatabase(base, name string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("parse the test database URL: %w", err)
	}
	u.Path = "/" + name
	u.RawPath = ""
	return u.String(), nil
}
