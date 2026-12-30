//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
	"github.com/robotelos/robotelos/runtime/dataplane/personalconn"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/platformtest"
)

// Personal connections (ADR 0060, robotelos/robotelos#946): a run of the engine reaches a service with the credential of the person it acts
// for, whom it knows from the message that started the work. The scenarios run over two sources that have nothing in common: the price of
// a shop and the status of an item in a catalogue.

const personalAccount = "00000000-0000-0000-0000-00000000aaa1"

var (
	anna = server.Principal{ID: "par_anna", Account: personalAccount, Display: "Anna", Via: server.ViaDirect}
	ben  = server.Principal{ID: "par_ben", Account: personalAccount, Display: "Ben", Via: server.ViaDirect}
)

// personalSource is a capability that needs a person's own credential: its provider finds it by the run and the capability only.
type personalSource struct {
	resolver *personalconn.Resolver
	client   *http.Client
}

func (p personalSource) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	cred, err := p.resolver.Resolve(ctx, c.RunID, c.Capability)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", engine.ErrRefused, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cred.Destination, bytes.NewReader(c.Input))
	if err != nil {
		return nil, fmt.Errorf("make the request: %w", err)
	}
	req.Header.Set("Authorization", cred.Token())
	req.Header.Set("Subject", c.Principal) // who the engine says the call is for, to compare with the credential
	res, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call the service: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("read the answer: %w", err)
	}
	return body, nil
}

func (personalSource) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// personalService answers every call and records whose credential each carried, as "subject credential".
type personalService struct {
	*httptest.Server
	mu    sync.Mutex
	calls []string
}

func newPersonalService(t *testing.T, answer string) *personalService {
	t.Helper()
	s := &personalService{}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.calls = append(s.calls, r.Header.Get("Subject")+" "+r.Header.Get("Authorization"))
		s.mu.Unlock()
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *personalService) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.calls)
	slices.Sort(out)
	return out
}

type personalCase struct{ name, capability, kind, answer, request, round string }

func personalCases() []personalCase {
	return []personalCase{
		{"price", "shop.price.get", "shop", `{"price":900}`, "Brief me on the camera price", briefPlan()},
		{"status", "catalog.item.get", "catalogue", `{"status":"granted"}`, "Tell me the status of the permit", briefItemPlan()},
	}
}

// personalWorld is a world whose capability of c needs a personal connection, with Anna and Ben each connected to the same service.
func personalWorld(t *testing.T, c personalCase, plans ...string) (*world, *personalService) {
	t.Helper()
	w := newWorldAs(t, anna, plans...)
	w.agent.Environment = "dev"
	w.catalog = watchCatalog(t)
	w.zone = "Europe/Berlin"
	w.interp.On(c.request, InterpretWork)
	// The database of the scenarios holds the engine chain beside the control chain, which the data chain never joins, so only the
	// tables of the connections come from it.
	data, err := migrate.LoadDir(platformtest.DataMigrationsDir(t))
	if err != nil {
		t.Fatal(err)
	}
	data = slices.DeleteFunc(data, func(m migrate.Migration) bool { return !strings.Contains(m.Name, "personal_connections") })
	if len(data) != 1 {
		t.Fatalf("%d migrations of the personal connections, want 1", len(data))
	}
	if err := migrate.Apply(w.ctx, pgtest.OpenDB(t, w.sch.Admin, 2), data); err != nil {
		t.Fatal(err)
	}
	broker, err := pgxpool.New(w.ctx, strings.Replace(w.sch.Engine, "robotelos_engine", "robotelos_broker", 1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(broker.Close)
	keys, err := fleetsecrets.NewFileKeyProviderFromKey(bytes.Repeat([]byte{7}, 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	store, err := personalconn.NewStore(broker, keys)
	if err != nil {
		t.Fatal(err)
	}
	resolver, err := personalconn.NewResolver(broker, keys, func(capability string) (string, bool) { return c.kind, capability == c.capability })
	if err != nil {
		t.Fatal(err)
	}
	service := newPersonalService(t, c.answer)
	for _, p := range []server.Principal{anna, ben} {
		if _, err := store.Connect(w.ctx, personalconn.Connection{
			AccountID: p.Account, Principal: p.ID, Environment: "dev", Kind: c.kind, Destination: service.URL, Via: p.Via,
		}, "credential-of-"+p.ID); err != nil {
			t.Fatal(err)
		}
	}
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, c.capability: personalSource{resolver, service.Client()}}
	return w, service
}

// PC1: two people of one account set up the same standing goal. Hours later, with nobody there, each round reads with the credential of
// the person who set it up, and every run says that this person came in directly.
func TestPC1_ARoundOfAStandingGoalUsesTheCredentialOfWhoSetItUp(t *testing.T) {
	for _, c := range personalCases() {
		t.Run(c.name, func(t *testing.T) {
			setUp := standingAnswerOf(`{"task":"` + c.request + `","calendar":{"at":"07:00","days":[1,2,3,4,5]}}`)
			w, service := personalWorld(t, c, setUp, setUp, c.round, c.round)
			w.start(w.engine("engine-1", engine.Hooks{}))
			for i, p := range []server.Principal{anna, ben} {
				conv, err := telephoneScenarioClient(t, w, p, "text").Start(w.ctx, "concierge", "Briefings")
				if err != nil {
					t.Fatal(err)
				}
				if err := conv.Send(w.ctx, c.request); err != nil {
					t.Fatal(err)
				}
				w.eventually("the standing goal of "+p.Display, func() bool {
					return w.count(`SELECT count(*) FROM robotelos_standing_goals WHERE status = 'ACTIVE'`) == i+1
				})
			}
			w.dueNow()
			w.eventually("both rounds to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 2
			})
			if got, want := service.seen(), []string{"par_anna credential-of-par_anna", "par_ben credential-of-par_ben"}; !slices.Equal(got, want) {
				t.Errorf("the service saw %q, want %q", got, want)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE owner_via IS DISTINCT FROM 'direct'`); n != 0 {
				t.Errorf("%d runs do not say that the person came in directly", n)
			}
			checkEngine(t, w.admin)
		})
	}
}

// PC2: a person for whom a gateway acts has the same id as one who connected. Their run keeps the path, and nothing is sent.
func TestPC2_APersonWhoCameThroughAGatewayUsesNoConnection(t *testing.T) {
	for _, c := range personalCases() {
		t.Run(c.name, func(t *testing.T) {
			w, service := personalWorld(t, c, c.round)
			w.start(w.engine("engine-1", engine.Hooks{}))
			viaGateway := ben
			viaGateway.Via, viaGateway.CallerClass = server.ViaGateway("portal"), "gateway"
			conv, err := telephoneScenarioClient(t, w, viaGateway, "text").Start(w.ctx, "concierge", "Briefings")
			if err != nil {
				t.Fatal(err)
			}
			if err := conv.Send(w.ctx, c.request); err != nil {
				t.Fatal(err)
			}
			w.eventually("the step to be refused", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1 AND state = 'FAILED'`, c.capability) == 1
			})
			time.Sleep(200 * time.Millisecond) // a second try would show now
			if calls := service.seen(); len(calls) != 0 {
				t.Errorf("the service was called: %q", calls)
			}
			if got := w.str(`SELECT DISTINCT owner_via FROM robotelos_engine_runs`); got != "gateway:portal" {
				t.Errorf("the run came by %q", got)
			}
		})
	}
}
