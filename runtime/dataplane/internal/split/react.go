// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split

import (
	"errors"

	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// ReactProcess turns on the execution of react releases and names the one model the process answers them with. The
// react step model of the process ignores the model and the parameters of a release (models.ReAct), so a release
// that asks for another model, another temperature or an output limit would run as something it did not say: it is
// refused instead (fail closed). The process has no output limit, so MaxOutputTokens is not a field here: a release
// that sets one is refused.
type ReactProcess struct {
	// Provider and Model are the model of the process, as a release names them.
	Provider, Model string
	// Temperature is the temperature of the process (0 today); a release that names one must name this value.
	Temperature float64
}

// Validate refuses a process that names no provider or no model.
func (p ReactProcess) Validate() error {
	if p.Provider == "" || p.Model == "" {
		return errors.New("the react option needs the provider and the name of the process model")
	}
	return nil
}

// The refusals of a react release that is clean but does not run on this process. Like the other react refusals
// they match ErrReactRefused and fleet.ErrUnsupportedStrategy and quote nothing of the release.
var (
	// ErrReactModel means the release names another model provider or name than the process runs.
	ErrReactModel = errors.New("the model is not the one this process runs")
	// ErrReactParameters means the release names a temperature other than the process's, or an output limit.
	ErrReactParameters = errors.New("the model settings differ from the ones this process applies")
)

// RouterOption changes how a Router judges a release.
type RouterOption func(*Router)

// WithReact makes the router admit a react release that passes the react rules and runs on the process model p. It is
// off by default: a router without it refuses every react release as not wired for execution.
func WithReact(p ReactProcess) RouterOption { return func(r *Router) { r.react = &p } }

// AdmitReact reads a react release artifact whose digest and schema the caller has checked and applies the rules of a
// run: those of CheckRunnable, then the process rules: the release names the model of p and, where it names a
// temperature (model.parameters or settings), the temperature of p; it sets no settings.maxOutputTokens. A parameter
// or setting the release does not name is accepted. model.maxOutputTokens is not read: it describes the model, not a
// limit of the run. Every refusal matches ErrReactRefused and fleet.ErrUnsupportedStrategy. The check reads the whole
// artifact, so a caller on a hot path must cache its verdict by digest.
func AdmitReact(artifact []byte, p ReactProcess) (releaseadmit.Config, releaseadmit.React, error) {
	cfg, checked, err := readReact(artifact)
	if err != nil {
		return releaseadmit.Config{}, releaseadmit.React{}, err
	}
	if err := checkProcess(cfg, p); err != nil {
		return releaseadmit.Config{}, releaseadmit.React{}, err
	}
	return cfg, checked, nil
}

func checkProcess(cfg releaseadmit.Config, p ReactProcess) error {
	if cfg.Model.Provider != p.Provider || cfg.Model.Name != p.Model {
		return refusal(ErrReactModel)
	}
	// CheckReact has refused any other parameter and a mistyped temperature, so what is left is a valid number.
	if t, named, _ := releaseadmit.Temperature(cfg.Model.Parameters); named && t != p.Temperature {
		return refusal(ErrReactParameters)
	}
	if v, named := cfg.Settings[releaseadmit.ParamTemperature]; named && v != nil {
		if t, isNumber := v.(float64); !isNumber || t != p.Temperature {
			return refusal(ErrReactParameters)
		}
	}
	if v, named := cfg.Settings["maxOutputTokens"]; named && v != nil {
		return refusal(ErrReactParameters)
	}
	return nil
}

// newRouter applies the options to r and refuses a react option that names no model.
func newRouter(r *Router, opts []RouterOption) (*Router, error) {
	for _, o := range opts {
		o(r)
	}
	if r.react != nil {
		if err := r.react.Validate(); err != nil {
			return nil, err
		}
	}
	return r, nil
}
