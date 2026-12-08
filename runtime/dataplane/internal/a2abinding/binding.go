// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2abinding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"github.com/robotelos/robotelos/protocol/server"
)

// routePrefix is where the binding lives, under the gateway's versioned routes.
const routePrefix = "/a2a/v1/agents/"

const (
	cardSegment1 = ".well-known"
	cardSegment2 = "agent-card.json"
)

// agentName is what an agent may be called in a URL. Names are looked up in the Directory, which
// decides what exists; this only keeps path tricks away from it.
var agentName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// Config is what the gateway gives the binding.
type Config struct {
	// Directory finds the agents of an account.
	Directory Directory
	// Authenticate turns a request into a principal, for example auth.HTTP of the gateway's
	// authenticator. Its account is the only account the binding ever uses.
	Authenticate func(*http.Request) (server.Principal, bool)
	// PublicURL is the address callers reach the gateway at, as it must appear in a card: an
	// absolute http or https URL without query, fragment or credentials. A path prefix is kept.
	PublicURL string
	// Logger receives internal failures. Nil means slog.Default.
	Logger *slog.Logger
	// RatePerSecond and Burst limit the requests of one account to the binding's routes. Zero means 20 a second with a
	// burst of 40; a RatePerSecond below zero switches the limit off. Wrap the Directory in a CachedDirectory to spare
	// the database.
	RatePerSecond float64
	Burst         int
	// Now is the clock of the limit; nil means time.Now.
	Now func() time.Time
}

// Binding serves A2A for the agents of a Directory.
type Binding struct {
	dir    Directory
	who    func(*http.Request) (server.Principal, bool)
	base   string // PublicURL without a trailing slash
	logger *slog.Logger
	rpc    http.Handler
	limit  *limits
}

// New validates cfg and returns a Binding.
func New(cfg Config) (*Binding, error) {
	if cfg.Directory == nil {
		return nil, errors.New("a2abinding: Directory is required")
	}
	if cfg.Authenticate == nil {
		return nil, errors.New("a2abinding: Authenticate is required")
	}
	u, err := url.Parse(cfg.PublicURL)
	switch {
	case err != nil:
		return nil, fmt.Errorf("a2abinding: PublicURL: %w", err)
	case u.Scheme != "http" && u.Scheme != "https", u.Host == "":
		return nil, fmt.Errorf("a2abinding: PublicURL %q must be an absolute http or https URL", cfg.PublicURL)
	case u.RawQuery != "" || u.Fragment != "" || u.User != nil:
		return nil, fmt.Errorf("a2abinding: PublicURL %q must not have a query, fragment or credentials", cfg.PublicURL)
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Binding{
		dir: cfg.Directory, who: cfg.Authenticate, logger: logger,
		base: strings.TrimRight(cfg.PublicURL, "/"),
		// M2 replaces the handler; until then every operation is refused.
		rpc:   a2asrv.NewJSONRPCHandler(refusingHandler{}),
		limit: newLimits(cfg.RatePerSecond, cfg.Burst, cfg.Now),
	}, nil
}

// Middleware answers the binding's routes and passes everything else to next. It has the shape of
// serve.Config.Middleware, so the gateway composes it like its other routes.
func (b *Binding) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rest, ok := strings.CutPrefix(r.URL.Path, routePrefix)
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			b.serve(w, r, rest)
		})
	}
}

func (b *Binding) serve(w http.ResponseWriter, r *http.Request, rest string) {
	// Authenticate first: nothing about which agents exist is told to an anonymous caller.
	p, ok := b.who(r)
	if !ok || p.Account == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="a2a"`)
		writeError(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	if b.limit != nil {
		if ok, wait := b.limit.allow(p.Account); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(wait.Seconds())))))
			writeError(w, http.StatusTooManyRequests, "too many requests")
			return
		}
	}
	segs := strings.Split(rest, "/")
	isCard := len(segs) == 3 && segs[1] == cardSegment1 && segs[2] == cardSegment2
	isRPC := len(segs) == 1
	if (!isCard && !isRPC) || !agentName.MatchString(segs[0]) {
		writeNotFound(w)
		return
	}
	agent, err := b.dir.PublicAgent(r.Context(), p.Account, segs[0])
	if errors.Is(err, ErrAgentNotFound) {
		writeNotFound(w)
		return
	}
	if err != nil {
		b.logger.ErrorContext(r.Context(), "a2a agent lookup failed", "agent", segs[0], "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if isRPC {
		r.Body = http.MaxBytesReader(w, r.Body, maxRPCBody)
		b.rpc.ServeHTTP(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	card := buildCard(agent, b.base+strings.TrimSuffix(routePrefix, "/")+"/"+segs[0])
	w.Header().Set("Content-Type", "application/json")
	// The card depends on the caller's account: shared caches must not keep it.
	w.Header().Set("Cache-Control", "private, no-cache")
	_ = json.NewEncoder(w).Encode(card)
}

func writeNotFound(w http.ResponseWriter) { writeError(w, http.StatusNotFound, "not found") }

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// maxRPCBody caps a JSON-RPC request body. A message with a few data parts is far smaller.
const maxRPCBody = 1 << 20

// refusingHandler refuses every operation until M2 brings the executor. It holds no state, so no
// default of the library decides what is stored, read or answered meanwhile.
type refusingHandler struct{}

var _ a2asrv.RequestHandler = refusingHandler{}

func (refusingHandler) GetTask(context.Context, *a2a.GetTaskRequest) (*a2a.Task, error) {
	return nil, a2a.ErrUnsupportedOperation
}

func (refusingHandler) ListTasks(context.Context, *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
	return nil, a2a.ErrUnsupportedOperation
}

func (refusingHandler) CancelTask(context.Context, *a2a.CancelTaskRequest) (*a2a.Task, error) {
	return nil, a2a.ErrUnsupportedOperation
}

func (refusingHandler) SendMessage(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
	return nil, a2a.ErrUnsupportedOperation
}

func (refusingHandler) SubscribeToTask(context.Context, *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
	return refused()
}

func (refusingHandler) SendStreamingMessage(context.Context, *a2a.SendMessageRequest) iter.Seq2[a2a.Event, error] {
	return refused()
}

func (refusingHandler) GetTaskPushConfig(context.Context, *a2a.GetTaskPushConfigRequest) (*a2a.PushConfig, error) {
	return nil, a2a.ErrUnsupportedOperation
}

func (refusingHandler) ListTaskPushConfigs(context.Context, *a2a.ListTaskPushConfigRequest) (*a2a.ListTaskPushConfigResponse, error) {
	return nil, a2a.ErrUnsupportedOperation
}

func (refusingHandler) CreateTaskPushConfig(context.Context, *a2a.PushConfig) (*a2a.PushConfig, error) {
	return nil, a2a.ErrUnsupportedOperation
}

func (refusingHandler) DeleteTaskPushConfig(context.Context, *a2a.DeleteTaskPushConfigRequest) error {
	return a2a.ErrUnsupportedOperation
}

func (refusingHandler) GetExtendedAgentCard(context.Context, *a2a.GetExtendedAgentCardRequest) (*a2a.AgentCard, error) {
	return nil, a2a.ErrUnsupportedOperation
}

func refused() iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) { yield(nil, a2a.ErrUnsupportedOperation) }
}
