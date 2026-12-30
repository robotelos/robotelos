// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package releaseagent is the protocol agent of one released goal_task agent: it admits the conversation
// (which pins the release), builds one model request from the release's instructions, personality and the
// conversation so far, and answers with the text the model wrote.
//
// It does not run tools, skills, goals, tasks or engine runs, has no circuit breaker (the caller wraps the agent),
// does not read secrets (the SecretRef of an ollama model is ignored and dropped without notice, because the
// local server takes no credential; a release of any other provider with a SecretRef is refused), does not map the release's model parameters
// (temperature and the like are not sent in this slice), and does not log message text.
package releaseagent

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/puddle/v2"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/configprovider"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// Admitter admits a conversation and returns the release it is pinned to.
type Admitter interface {
	Admit(ctx context.Context, accountID, agentID, environment string, c split.Conversation) (configprovider.Admission, error)
}

// Completer asks a model once for free text.
type Completer interface {
	Complete(ctx context.Context, provider string, spec models.Spec, instructions string, messages []models.Message) (string, error)
}

// Config configures an Agent.
type Config struct {
	Admitter      Admitter
	Completer     Completer
	Conversations store.Store
	Environment   string
	AgentID       string
	// Personal says that the agent is personal (ADR 0063): a direct conversation first admitted to it follows the eligible
	// release instead of keeping its first pin.
	Personal bool
}

// Messages a person reads when a turn is refused. They name no internals.
const (
	msgNotDeployed  = "This agent is not deployed here."
	msgCannotRun    = "This release of the agent cannot run in this deployment."
	msgPrincipal    = "You are not allowed to talk to this agent."
	msgConversation = "This conversation cannot be used with this agent."
	msgIntegrity    = "This release of the agent failed an integrity check and was not run."
	msgUnreadable   = "This release of the agent uses settings this deployment cannot read."
	msgModel        = "The model of this release is not available in this deployment."
	msgAccount      = "This conversation has no account this agent can serve."
	msgNoResume     = "This agent has no work to resume."
)

// Agent answers for one control-plane agent id.
type Agent struct {
	cfg Config
}

// New returns the agent of one control-plane agent id.
func New(cfg Config) (*Agent, error) {
	switch {
	case cfg.Admitter == nil:
		return nil, errors.New("releaseagent: an admitter is required")
	case cfg.Completer == nil:
		return nil, errors.New("releaseagent: a completer is required")
	case cfg.Conversations == nil:
		return nil, errors.New("releaseagent: a conversation store is required")
	case cfg.Environment == "":
		return nil, errors.New("releaseagent: an environment is required")
	case cfg.AgentID == "":
		return nil, errors.New("releaseagent: an agent id is required")
	}
	return &Agent{cfg: cfg}, nil
}

func refuse(msg string) protocol.AgentTurn {
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart(msg)}, Outcome: "failed"}
}

// kindDirect is the protocol's kind of a conversation between one person and one agent.
const kindDirect = "direct"

// assistant says whether the conversation is a personal agent's conversation with its person (ADR 0063): a direct one. Its
// one member who is not the agent is the instance's verified principal, because a direct conversation never changes its
// members and the server refuses a gateway credential there. A group conversation of a personal agent is ordinary.
func (a *Agent) assistant(conv protocol.ConversationContent) bool {
	return a.cfg.Personal && conv.Kind == kindDirect
}

// cohort is the rollout cohort of a turn from the principal: for a personal agent's conversation with its person, the
// instance (ADR 0063: environment, agent and verified principal; the account is the candidate's own), so the whole assistant
// is on one variant. Other conversations have none, and each is placed on its own.
func (a *Agent) cohort(conv protocol.ConversationContent, principal string) string {
	if !a.assistant(conv) || principal == "" {
		return ""
	}
	return Cohort(a.cfg.Environment, a.cfg.AgentID, principal)
}

// Cohort is the rollout cohort of the assistant instance of a principal: a fixed-length digest of the environment, the agent
// and the principal.
func Cohort(environment, agentID, principal string) string {
	sum := sha256.Sum256([]byte(environment + "\x00" + agentID + "\x00" + principal))
	return hex.EncodeToString(sum[:])
}

// Reply implements server.Agent. A refusal is a failed turn with a message and no error; an outage is
// server.ErrAgentUnavailable only while ctx is live; every other failure is a plain error.
func (a *Agent) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	if len(history) == 0 {
		return protocol.AgentTurn{}, errors.New("releaseagent: no message to answer")
	}
	last := history[len(history)-1]
	conv, err := a.conversation(ctx, last.ConversationID)
	if err != nil {
		return protocol.AgentTurn{}, a.fail(ctx, "read the conversation", err)
	}
	if !isUUID(conv.HomeAccount) {
		return refuse(msgAccount), nil
	}
	adm, err := a.cfg.Admitter.Admit(ctx, conv.HomeAccount, a.cfg.AgentID, a.cfg.Environment, split.Conversation{
		ID: last.ConversationID,
		Attributes: split.Attributes{
			Channel: conv.Channel, CallerClass: conv.CallerClass, Labels: conv.Labels, Principal: last.Sender, Follows: a.assistant(conv),
			Cohort: a.cohort(conv, last.Sender),
		},
	})
	if err != nil {
		if msg := admitRefusal(err); msg != "" {
			return refuse(msg), nil
		}
		return protocol.AgentTurn{}, a.fail(ctx, "admit the conversation", err)
	}
	c := adm.Config
	switch {
	case len(c.Unreadable) > 0:
		return refuse(msgUnreadable), nil
	case c.Model.SecretRef != "" && c.Model.Provider != models.ProviderOllama:
		// An ollama server takes no credential, so its SecretRef is ignored; any other provider needs the
		// credential this slice cannot read.
		return refuse(msgModel), nil
	case c.Model.Provider != models.ProviderOllama && c.Model.Provider != models.ProviderAzure:
		return refuse(msgModel), nil
	}
	messages := modelMessages(history, server.Heard(ctx))
	if len(messages) == 0 {
		return protocol.AgentTurn{}, errors.New("releaseagent: the history holds no text to answer")
	}
	out, err := a.cfg.Completer.Complete(ctx, c.Model.Provider, models.Spec{Name: c.Model.Name}, instructions(c), messages)
	if err != nil {
		if errors.Is(err, models.ErrModelNotServed) {
			return refuse(msgModel), nil
		}
		return protocol.AgentTurn{}, a.fail(ctx, "ask the model", err)
	}
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart(out)}}, nil
}

// Resume implements server.Agent. A release agent has no work that waits for a person.
func (a *Agent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return refuse(msgNoResume), nil
}

var _ server.Agent = (*Agent)(nil)

// conversation reads the conversation event: the home account and the origin of the conversation.
func (a *Agent) conversation(ctx context.Context, id string) (protocol.ConversationContent, error) {
	var c protocol.ConversationContent
	// The conversation event names the home account: no account is known before it.
	err := a.cfg.Conversations.View(store.AsSystem(ctx), id, func(r store.Reader) error {
		ev, ok := r.Latest(protocol.TypeConversation, "")
		if !ok {
			return errors.New("the conversation has no conversation event")
		}
		if err := json.Unmarshal(ev.Event.Content, &c); err != nil {
			return fmt.Errorf("decode the conversation event: %w", err)
		}
		return nil
	})
	if err != nil {
		return protocol.ConversationContent{}, fmt.Errorf("view %s: %w", id, err)
	}
	return c, nil
}

// admitRefusal is the message for an admission error that is a refusal, matched by sentinel, or "".
func admitRefusal(err error) string {
	switch {
	case errors.Is(err, releasestore.ErrNotActive):
		return msgNotDeployed
	case errors.Is(err, fleet.ErrUnsupportedStrategy), errors.Is(err, configprovider.ErrUnsupportedStrategy),
		errors.Is(err, fleet.ErrUnsupportedSchema), errors.Is(err, configprovider.ErrUnsupportedSchema),
		errors.Is(err, configprovider.ErrCapabilityPin):
		return msgCannotRun
	case errors.Is(err, configprovider.ErrPrincipalNotAllowed):
		return msgPrincipal
	case errors.Is(err, split.ErrInvalidConversation):
		return msgConversation
	case errors.Is(err, releasestore.ErrDigestMismatch):
		return msgIntegrity
	}
	return ""
}

// fail wraps err with the operation. It is server.ErrAgentUnavailable, so that the server requeues the turn, only
// for an outage of the model server or the data pool and only while ctx is live: with a dead context (the turn
// timeout or a cancel) the error is plain, so that the server fails the turn, but it still wraps err, so that a
// breaker's models.IsOutage keeps matching.
func (a *Agent) fail(ctx context.Context, op string, err error) error {
	if (models.IsOutage(err) || dataPoolDown(err)) && ctx.Err() == nil {
		return fmt.Errorf("releaseagent: %s: %w: %w", op, server.ErrAgentUnavailable, err)
	}
	return fmt.Errorf("releaseagent: %s: %w", op, err)
}

// dataPoolDown reports a failure to reach the data database: the connection, not the query.
func dataPoolDown(err error) bool {
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) {
		return true
	}
	if errors.Is(err, puddle.ErrClosedPool) { // a pgx pool that was closed: nothing can be acquired from it
		return true
	}
	if errors.Is(err, pgconn.ErrConnClosed) { // the socket went away under a statement, for example a cut path
		return true
	}
	if _, ok := errors.AsType[*pgconn.ConnectError](err); ok {
		return true
	}
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok {
		// 08 connection exception, 57P01 to 57P03 shutdown or not ready, 53300 too many connections.
		return strings.HasPrefix(pe.Code, "08") || pe.Code == "57P01" || pe.Code == "57P02" || pe.Code == "57P03" || pe.Code == "53300"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	_, ok := errors.AsType[net.Error](err)
	return ok
}

// isUUID reports whether s is a UUID in its canonical form.
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	_, err := uuid.Parse(s)
	return err == nil
}

// instructions is the release's instructions, then its personality as a short style paragraph.
func instructions(c configprovider.Config) string {
	out := c.Instructions
	if p := strings.TrimSpace(c.Personality); p != "" {
		out += "\n\nStyle: " + p
	}
	return out
}

// modelMessages maps the message events of history to model messages: an event written by an agent is the model's
// turn, every other one is the person's. A message without text is left out. An agent message the server lists in
// heard (server.Heard: the person who wrote the turn's message did not hear it in full, ADR 0038 A8) is followed by a
// separate note in the person's role, written by code and marked as a system note; the agent message's own text is
// never changed. With no heard entries the result is exactly what it was before notes existed. The note has the user
// role, so a person can type text that looks like it. No guard marks the real one apart and no instruction grants a
// "[System note]" any special trust, so nothing here may treat one as more than the person's word.
func modelMessages(history []protocol.Event, heard []server.HeardReply) []models.Message {
	notes := make(map[string]server.HeardReply, len(heard))
	for _, h := range heard {
		notes[h.EventID] = h
	}
	var out []models.Message
	for _, e := range history {
		if e.Type != protocol.TypeMessage {
			continue
		}
		var c protocol.MessageContent
		if json.Unmarshal(e.Content, &c) != nil {
			continue
		}
		var texts []string
		for _, p := range c.Parts {
			if p.Text != nil && *p.Text != "" {
				texts = append(texts, *p.Text)
			}
		}
		if len(texts) == 0 {
			continue
		}
		role := models.RoleUser
		if c.Agent != nil {
			role = models.RoleModel
		}
		out = append(out, models.Message{Role: role, Text: strings.Join(texts, "\n")})
		if h, ok := notes[e.EventID]; ok && c.Agent != nil {
			out = append(out, models.Message{Role: models.RoleUser, Text: heardNote(h)})
		}
	}
	return out
}

// heardNote is the one-line note on a reply the person did not hear in full. The heard text is quoted with %q, so a
// quote or a line break in it cannot end the quotation or the line. Times are whole seconds, rounded half up, and a
// time above 0 ms reads as at least 1 s; they are estimates (ADR 0038 M5), hence "about".
func heardNote(h server.HeardReply) string {
	switch {
	case h.PlayedMs <= 0:
		return "[System note] The person heard nothing of this message."
	case h.HeardText != "":
		return fmt.Sprintf("[System note] The person heard only: %q (about %d of %d s). The rest was not heard.",
			h.HeardText, seconds(h.PlayedMs), seconds(h.TotalMs))
	}
	return fmt.Sprintf("[System note] This message was cut off, the heard part is unknown (about %d of %d s).",
		seconds(h.PlayedMs), seconds(h.TotalMs))
}

// seconds rounds milliseconds to whole seconds, half up, and gives at least 1 for any time above 0.
func seconds(ms int) int {
	if ms <= 0 {
		return 0
	}
	return max((ms+500)/1000, 1)
}
