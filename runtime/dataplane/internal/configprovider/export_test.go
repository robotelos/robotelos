// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider

import (
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// SpyOnReactChecks makes the provider report every react check and every parse of a release it makes, so that a test
// can count them.
func SpyOnReactChecks(p *Provider, checked, parsed func()) {
	admit, parse := p.admitReact, p.parse
	p.admitReact = func(artifact []byte, proc split.ReactProcess) (releaseadmit.Config, releaseadmit.React, error) {
		checked()
		return admit(artifact, proc)
	}
	p.parse = func(environment string, r releasestore.Release) (Config, error) {
		parsed()
		return parse(environment, r)
	}
}
