// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// modelMeta is the metadata block of a Model file. A model has no scope: its name is unique within the account.
type modelMeta struct {
	Name string `yaml:"name"`
	// Generation, when set, is the version of the stored model the file is based on.
	Generation *int64 `yaml:"generation"`
}

// ---- Model ---------------------------------------------------------------------------------------------

func buildApplyModel(label string, raw []byte) (applier, error) {
	var doc struct {
		APIVersion string    `yaml:"apiVersion"`
		Kind       string    `yaml:"kind"`
		Metadata   modelMeta `yaml:"metadata"`
		Status     any       `yaml:"status"` // written by get, ignored by apply
		Spec       struct {
			Type            string            `yaml:"type"`
			Provider        string            `yaml:"provider"`
			ProviderModelID string            `yaml:"providerModelId"`
			AuthStrategy    string            `yaml:"authStrategy"`
			AuthConfig      map[string]any    `yaml:"authConfig"`
			ContextWindow   *int64            `yaml:"contextWindow"`
			MaxOutputTokens *int64            `yaml:"maxOutputTokens"`
			Labels          map[string]string `yaml:"labels"`
			Capabilities    []string          `yaml:"capabilities"`
		} `yaml:"spec"`
	}
	if err := decodeStrict(label, raw, &doc); err != nil {
		return nil, err
	}
	meta, s := doc.Metadata, doc.Spec
	if meta.Name == "" {
		return nil, fmt.Errorf("%s: metadata.name is required", label)
	}
	if g := meta.Generation; g != nil && (*g < 1 || *g > math.MaxInt32) {
		return nil, fmt.Errorf("%s: metadata.generation must be a model version between 1 and %d, got %d", label, math.MaxInt32, *g)
	}
	// The file states the whole model, so the type is named: an update keeps the stored type when none is sent, and a
	// create defaults to chat, which would make an omitted type mean two things.
	for _, required := range []struct{ key, value string }{
		{"spec.type", s.Type}, {"spec.provider", s.Provider}, {"spec.providerModelId", s.ProviderModelID}, {"spec.authStrategy", s.AuthStrategy},
	} {
		if strings.TrimSpace(required.value) == "" {
			return nil, fmt.Errorf("%s: %s is required", label, required.key)
		}
	}
	if err := checkModelPairing(s.Provider, s.AuthStrategy); err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	spec := &controlplanev1.ModelSpec{
		Name: meta.Name, ModelType: s.Type, Provider: s.Provider, ProviderModelId: s.ProviderModelID, AuthStrategy: s.AuthStrategy,
		Labels: s.Labels, Capabilities: s.Capabilities,
	}
	if s.AuthConfig != nil {
		cfg, err := structpb.NewStruct(s.AuthConfig)
		if err != nil {
			return nil, fmt.Errorf("%s: spec.authConfig: %w", label, err)
		}
		spec.AuthConfig = cfg
	}
	for _, limit := range []struct {
		key  string
		in   *int64
		into **int32
	}{{"spec.contextWindow", s.ContextWindow, &spec.ContextWindow}, {"spec.maxOutputTokens", s.MaxOutputTokens, &spec.MaxOutputTokens}} {
		if limit.in == nil {
			continue
		}
		if *limit.in < 1 || *limit.in > math.MaxInt32 {
			return nil, fmt.Errorf("%s: %s must be between 1 and %d tokens, got %d; leave it out for no limit", label, limit.key, math.MaxInt32, *limit.in)
		}
		v := int32(*limit.in)
		*limit.into = &v
	}
	return func(ctx context.Context, c platformClients, acct string) (applyResult, error) {
		return applyStoredModel(ctx, c, acct, meta, spec)
	}, nil
}

// checkModelPairing holds the one rule about the provider and the authentication that the file shares with the server:
// an Ollama server takes no credential, and nothing else goes without one.
func checkModelPairing(provider, authStrategy string) error {
	if (authStrategy == "none") != (provider == "ollama") {
		return errors.New("spec.authStrategy none goes with spec.provider ollama and no other: an Ollama server takes no credential")
	}
	return nil
}

func applyStoredModel(ctx context.Context, c platformClients, acct string, meta modelMeta, spec *controlplanev1.ModelSpec) (applyResult, error) {
	stored, err := findModel(ctx, c, acct, meta.Name)
	if err != nil {
		return applyResult{}, err
	}
	if stored == nil {
		if meta.Generation != nil {
			return applyResult{}, fmt.Errorf("metadata.generation is %d, but no model %q exists to be at that version; remove the generation to create it", *meta.Generation, meta.Name)
		}
		saved, err := c.Models.CreateModel(ctx, &controlplanev1.CreateModelRequest{AccountId: acct, Spec: spec})
		if err != nil {
			return applyResult{}, fmt.Errorf("create model %q: %w", meta.Name, err)
		}
		return modelResult(saved, fmt.Sprintf("model/%s created version %d", meta.Name, saved.GetVersion())), nil
	}

	// The version, updated_at and archived state are read once; the update is built on that version, and the server
	// decides whether anything changed.
	current, err := c.Models.GetModel(ctx, &controlplanev1.GetModelRequest{AccountId: acct, ModelId: stored.GetId()})
	if err != nil {
		return applyResult{}, fmt.Errorf("read model %q: %w", meta.Name, err)
	}
	version := current.GetVersion()
	if g := meta.Generation; g != nil && *g != int64(version) {
		return applyResult{}, fmt.Errorf("metadata.generation is %d, but the stored model %q is at version %d; nothing was written", *g, meta.Name, version)
	}
	saved, err := c.Models.UpdateModel(ctx, &controlplanev1.UpdateModelRequest{AccountId: acct, ModelId: current.GetId(), Spec: spec, ExpectedVersion: &version})
	if err != nil {
		return applyResult{}, modelConflict(err, meta.Name, version)
	}
	suffix := ""
	if !saved.GetIsActive() {
		suffix = " (archived)"
	}
	line := fmt.Sprintf("model/%s unchanged version %d%s", meta.Name, saved.GetVersion(), suffix)
	if saved.GetVersion() != version || !proto.Equal(saved.GetUpdatedAt(), current.GetUpdatedAt()) {
		line = fmt.Sprintf("model/%s changed: was version %d (updated_at %s), now version %d%s", meta.Name, version, formatTime(current.GetUpdatedAt()), saved.GetVersion(), suffix)
	}
	return modelResult(saved, line), nil
}

// findModel looks the model up by its exact name, archived ones included: the name is unique per account across them.
// The list matches by substring and ignores case, so the match is made here.
func findModel(ctx context.Context, c platformClients, acct, name string) (*controlplanev1.Model, error) {
	rows, err := allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.Model], error) {
		page, err := c.Models.ListModels(ctx, &controlplanev1.ListModelsRequest{AccountId: acct, Query: name, IncludeArchived: true, PageSize: 100, PageToken: token})
		return pageResult[*controlplanev1.Model]{page.GetModels(), page.GetNextPageToken(), page.GetTotalSize()}, err
	})
	if err != nil {
		return nil, fmt.Errorf("look up model %q: %w", name, err)
	}
	for _, m := range rows {
		if m.GetName() == name {
			return m, nil
		}
	}
	return nil, nil
}

// modelResult keeps the settings out of the JSON output: the server accepts secret-looking keys in them, so they are
// never printed. The credential is not part of the Model at all.
func modelResult(saved *controlplanev1.Model, line string) applyResult {
	shown := proto.Clone(saved).(*controlplanev1.Model)
	shown.AuthConfig = nil
	return applyResult{line: line, message: shown}
}

// modelConflict names the stored version when the model moved on between the read and the write.
func modelConflict(err error, name string, read int32) error {
	if status.Code(err) != codes.Aborted {
		return fmt.Errorf("update model %q: %w", name, err)
	}
	for _, d := range status.Convert(err).Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetReason() == "VERSION_CONFLICT" {
			if current := info.GetMetadata()["current_version"]; current != "" {
				return fmt.Errorf("model %q changed while it was applied (read version %d, stored version %s); nothing was written, apply again: %w", name, read, current, err)
			}
		}
	}
	return fmt.Errorf("update model %q: %w", name, err)
}
