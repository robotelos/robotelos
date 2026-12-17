// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package trials is the job directory of robotelos test run: every trial (a spec, a repeat) is stored
// on disk as one or more attempts, so that an interrupted job can be continued without running
// again what is done and without hiding what is not known.
//
// The layout is
//
//	DIR/job.json   DIR/plan.json   DIR/result.json   DIR/lock
//	DIR/trials/<cell-digest>-r<n>/attempt-<m>/{intent.json, conversation.json, trajectory.json, scores.json, evidence.json, attempt.json}
//	DIR/regrades/<n>/{result.json, meta.json, trials/<cell-digest>-r<n>/scores.json}
//
// intent.json is written, and flushed, before the target is contacted at all. attempt.json is written
// last and carries the digests of the other files of the attempt, so an attempt is finished exactly
// when attempt.json is there and every digest holds. An attempt with an intent and no attempt.json is
// UNKNOWN: it is never deleted and never run again silently. docs/architecture/robotelos-agent/PROPOSAL-EVAL-PLATFORM.md
// (section 5.2 and the S3a paragraph of section 12) is the design.
package trials

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/judge"
)

// Formats of the files.
const (
	JobFormat     = "robotelos.job-dir/1"
	planFormat    = "robotelos.plan/1"
	intentFormat  = "robotelos.intent/1"
	attemptFormat = "robotelos.attempt/1"
)

// Statement is what the target said about itself when the job started: the environment and the
// effects mode of its discovery document.
type Statement struct {
	Environment string `json:"environment"`
	Effects     string `json:"effects_mode,omitempty"`
}

// JobTarget is where the target is. The token is never stored, only the name of the environment
// variable that holds it.
type JobTarget struct {
	URL          string `json:"url"`
	DiscoveryURL string `json:"discovery_url,omitempty"`
	Transport    string `json:"transport,omitempty"`
	Agent        string `json:"agent"`
	TokenEnv     string `json:"token_env"`
	InspectURL   string `json:"inspect_url,omitempty"`
	EffectsURL   string `json:"effects_url,omitempty"`
}

// Source says where the specs came from, so that resume can read them again.
type Source struct {
	Specs       string `json:"specs,omitempty"`
	Catalog     string `json:"catalog,omitempty"`
	CatalogRoot string `json:"catalog_root,omitempty"`
	Tier        string `json:"tier,omitempty"`
}

// SpecDigest is the digest of one spec as it was when the job started.
type SpecDigest struct {
	ID     string `json:"id"`
	Digest string `json:"digest"`
}

// Job is job.json.
type Job struct {
	Format      string       `json:"format"`
	ToolVersion string       `json:"tool_version"`
	CreatedAt   time.Time    `json:"created_at"`
	Source      Source       `json:"source"`
	Specs       []SpecDigest `json:"specs"`
	K           int          `json:"k"`
	Profile     string       `json:"profile,omitempty"`
	Evidence    string       `json:"evidence,omitempty"`
	QuietMS     int64        `json:"quiet_ms,omitempty"`
	FirstWaitMS int64        `json:"first_wait_ms,omitempty"`
	Channel     string       `json:"channel"`
	Target      JobTarget    `json:"target"`
	Statement   Statement    `json:"statement"`
	// Driving is, for every spec id, the digest of what drives its conversation without what only grading reads (e2e.DrivingDigest).
	// It is not part of Specs: resume compares those and not this.
	Driving map[string]string `json:"driving_digests,omitempty"`
	// Personas says, by spec id, which persona file a spec is played with; nil: none, and nothing of it is written. The caller sets it in
	// Config.Job with the resolver in Config.Options.Persona; resume and diff refuse another digest.
	Personas map[string]Persona `json:"personas,omitempty"`
	// JudgeModel and JudgeURL say which model judges the specs with a judge criterion; empty: none, and nothing of it is written. The
	// caller sets them in Config.Job with the judge in Config.Options.Judge; resume refuses another. Its verdicts are advisory, so diff
	// does not compare them.
	JudgeModel string `json:"judge_model,omitempty"`
	JudgeURL   string `json:"judge_model_url,omitempty"`
	// Matrix is the personas every spec runs K times with; nil without a matrix, and then nothing of it is written. A matrix job has no
	// Personas; the caller sets Matrix in Config.Job with the resolvers in Config.Trial.
	Matrix []MatrixPersona `json:"persona_matrix,omitempty"`
	// UserModel says which model plays the users of the specs with a user block; the zero value: none, and no field of it is written.
	UserModel
}

// Persona sources of a job's records. A record without a source is of an older job: with a path it is a file, without one it is as-written.
const (
	SourceFile    = "file"
	SourceAccount = "account"
)

// AccountRef says that a persona was read from an account, and holds the snapshot a resume plays it from: resume never asks the account
// again. The snapshot is the compact JSON of the PersonaSpec as the run played it (personas.Snapshot); its digest is the record's digest.
// Source is SourceFile for a persona file (the other fields are then empty) and empty in a job of an older version.
type AccountRef struct {
	Source    string          `json:"source,omitempty"`
	AccountID string          `json:"account_id,omitempty"`
	PersonaID string          `json:"persona_id,omitempty"`
	Version   int32           `json:"version,omitempty"` // of the stored persona; not compared: the digest is
	Snapshot  json.RawMessage `json:"snapshot,omitempty"`
}

// Persona is the persona a spec of a job is played with: a file (Path is where resume reads it again) or an account persona (AccountRef
// holds what resume reads). Path and the version are not compared: the digest is.
type Persona struct {
	Name   string `json:"name"`
	Path   string `json:"path,omitempty"`
	Digest string `json:"digest"` // as e2e.PersonaRefOf makes it
	AccountRef
}

// UserModel is the model user of a job. Seed and Temperature are pointers because 0 is a value of both. The caller sets it in Config.Job;
// resume and diff refuse another.
type UserModel struct {
	Model         string   `json:"user_model,omitempty"`
	URL           string   `json:"user_model_url,omitempty"`
	PromptVersion string   `json:"user_prompt_version,omitempty"`
	Seed          *int64   `json:"user_seed,omitempty"`
	Budget        int      `json:"user_budget,omitempty"`
	Temperature   *float64 `json:"user_temperature,omitempty"`
	// PromptSource is builtin or file, and PromptDigest the digest of the rules text, which is never stored.
	PromptSource string `json:"user_prompt_source,omitempty"`
	PromptDigest string `json:"user_prompt_digest,omitempty"`
	// PromptFile is where resume reads the text again. It is not compared: the digest is.
	PromptFile string `json:"user_prompt_file,omitempty"`
}

// fields are the settings as text, by the name a refusal uses.
func (u UserModel) fields() [8][2]string {
	seed, temperature := "", ""
	if u.Seed != nil {
		seed = strconv.FormatInt(*u.Seed, 10)
	}
	if u.Temperature != nil {
		temperature = strconv.FormatFloat(*u.Temperature, 'g', -1, 64)
	}
	return [8][2]string{
		{"user model", u.Model},
		{"user model address", u.URL},
		{"user prompt version", u.PromptVersion},
		{"user prompt source", u.PromptSource},
		{"user prompt digest", u.PromptDigest},
		{"user seed", seed},
		{"user budget", strconv.Itoa(u.Budget)},
		{"user temperature", temperature},
	}
}

// PlanTrial is one trial of the plan.
type PlanTrial struct {
	ID         string `json:"id"` // <cell-digest>-r<n>, the name of its directory
	Cell       string `json:"cell"`
	SpecID     string `json:"spec_id"`
	SpecDigest string `json:"spec_digest"`
	Repeat     int    `json:"repeat"`
	Persona    string `json:"persona,omitempty"` // of a persona matrix
}

// Plan is plan.json.
type Plan struct {
	Format string      `json:"format"`
	Trials []PlanTrial `json:"trials"`
}

// Intent is intent.json: what is about to be done, written before the target is contacted.
// Deadline is a wall-clock time. The command id of the first command (PROPOSAL section 5.2) is not
// in it yet: the protocol client's Start takes none.
type Intent struct {
	Format    string    `json:"format"`
	AttemptID string    `json:"attempt_id"`
	Trial     string    `json:"trial"`
	Attempt   int       `json:"attempt"`
	StartedAt time.Time `json:"started_at"`
	Deadline  time.Time `json:"deadline"`
}

// ConversationRecord is conversation.json, written once, right after the conversation was started.
type ConversationRecord struct {
	ConversationID string    `json:"conversation_id"`
	At             time.Time `json:"at"`
}

// AttemptRecord is attempt.json, the commit of an attempt: written last, with the digest of every
// other file of the attempt.
type AttemptRecord struct {
	Format     string            `json:"format"`
	AttemptID  string            `json:"attempt_id"`
	Trial      string            `json:"trial"`
	Attempt    int               `json:"attempt"`
	FinishedAt time.Time         `json:"finished_at"`
	Verdict    evals.Verdict     `json:"verdict"`
	Files      map[string]string `json:"files"`
}

// Trajectory is trajectory.json: what happened.
type Trajectory struct {
	Transcript evals.Transcript `json:"transcript,omitempty"`
	Voice      *e2e.VoiceResult `json:"voice,omitempty"`
	ReplyMS    []int64          `json:"reply_ms,omitempty"`
	DurationMS int64            `json:"duration_ms"`
	// Persona is the persona the run was played with; nil when none.
	Persona *e2e.PersonaRef `json:"persona,omitempty"`
	// CallNotRun says that the call part of the spec was left out, over text.
	CallNotRun bool `json:"call_not_run,omitempty"`
}

// Scores is scores.json: what was made of it.
type Scores struct {
	Verdict       evals.Verdict     `json:"verdict"`
	Pass          bool              `json:"pass"`
	Error         string            `json:"error,omitempty"`
	Findings      []evals.Finding   `json:"findings,omitempty"`
	Skipped       []evals.Criterion `json:"not_checked,omitempty"`
	NotApplicable []evals.Criterion `json:"not_applicable,omitempty"`
	Attribution   string            `json:"attribution,omitempty"`
	// Judge is advisory and not part of the grading: a regrade writes none.
	Judge []judge.Result `json:"judge,omitempty"`
}

// Refusal is an error that is a usage error: the job directory, the target or the specs are not
// what the job needs, and nothing was run. The tool exits with the usage code.
type Refusal struct{ Msg string }

func (r *Refusal) Error() string { return r.Msg }

func refuse(msg string, a ...any) error { return &Refusal{Msg: fmt.Sprintf(msg, a...)} }

func splitRun(r e2e.RunResult) (Trajectory, Scores) {
	return Trajectory{Transcript: r.Transcript, Voice: r.Voice, ReplyMS: r.ReplyMS, DurationMS: r.DurationMS, Persona: r.Persona, CallNotRun: r.CallNotRun},
		Scores{Verdict: r.Verdict, Pass: r.Pass, Error: r.Error, Findings: r.Findings, Skipped: r.Skipped, NotApplicable: r.NotApplicable, Attribution: r.Attribution, Judge: r.Judge}
}

func joinRun(t Trajectory, s Scores) e2e.RunResult {
	return e2e.RunResult{
		Verdict: s.Verdict, Pass: s.Pass, Error: s.Error, Findings: s.Findings, Skipped: s.Skipped, NotApplicable: s.NotApplicable,
		Transcript: t.Transcript, Voice: t.Voice, Attribution: s.Attribution, DurationMS: t.DurationMS, ReplyMS: t.ReplyMS, Persona: t.Persona,
		Judge: s.Judge, CallNotRun: t.CallNotRun,
	}
}
