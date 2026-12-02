// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accounts

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/keycloakadmin"
)

type keycloakIdentityDeleter struct {
	client *keycloakadmin.Client
	issuer string
}

// NewKeycloakIdentityDeleter returns an IdentityDeleter backed by the Keycloak admin API.
func NewKeycloakIdentityDeleter(client *keycloakadmin.Client, issuer string) IdentityDeleter {
	return &keycloakIdentityDeleter{client: client, issuer: strings.TrimRight(strings.TrimSpace(issuer), "/")}
}

// WithKeycloakIdentityDeleter wires Keycloak admin delete and the realm issuer filter for self-service erasure.
func WithKeycloakIdentityDeleter(client *keycloakadmin.Client, issuer string) Option {
	trimmed := strings.TrimRight(strings.TrimSpace(issuer), "/")
	return func(s *Service) {
		s.identityDeleter = NewKeycloakIdentityDeleter(client, trimmed)
		s.identityIssuer = trimmed
	}
}

func (d *keycloakIdentityDeleter) DeleteIdentityUser(ctx context.Context, issuer, subject string) error {
	if d.client == nil {
		return errors.New("keycloak identity deleter is not configured")
	}
	got := strings.TrimRight(strings.TrimSpace(issuer), "/")
	if got != d.issuer {
		return fmt.Errorf("issuer %q does not match configured issuer %q", issuer, d.issuer)
	}
	err := d.client.DeleteUser(ctx, strings.TrimSpace(subject))
	if errors.Is(err, core.ErrNotFound) {
		return nil
	}
	return err
}
