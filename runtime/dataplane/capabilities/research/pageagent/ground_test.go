// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pageagent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

// read grounds one offer on one page of a shop that sells everything.
func read(t *testing.T, text string, o research.Offer) research.Offer {
	t.Helper()
	site := Site{Name: "Shop", Subjects: []string{"x"}, StartURLs: []string{"https://shop.example/"}, Domains: []string{"shop.example"}, Terms: "t"}
	o.Evidence = []research.Evidence{{URL: "https://shop.example/p"}}
	got := ground(site, Answer{Pages: []Page{{URL: "https://shop.example/p", Text: text, RetrievedAt: t0}}, Offers: []research.Offer{o}})
	return got[0]
}

func price(o research.Offer) string {
	if o.OneTime == nil {
		return "-"
	}
	return *o.OneTime
}

// Numbers are read as the page writes them, for unrelated kinds of offer: a machine priced in francs with an apostrophe, a price with a
// thousands point on a page that writes decimal commas, a unit price with three decimals, and a non-breaking space before the sign.
func TestAPriceIsReadAsThePageWritesIt(t *testing.T) {
	laptop := func(p string) research.Offer {
		return research.Offer{Seller: "Rechner", Name: "Book 14", Currency: "CHF", OneTime: new(p)}
	}
	for name, tc := range map[string]struct {
		text, claim, want string
	}{
		"an apostrophe joins thousands":          {"Book 14 von Rechner, CHF 1'299.00", "1299.00", "1299.00"},
		"a part of it is no price":               {"Book 14 von Rechner, CHF 1'299.00", "299.00", "-"},
		"a space before decimals joins":          {"Book 14 von Rechner: 1 299,00 CHF", "1299", "1299"},
		"a thousands point on a comma page":      {"Book 14 von Rechner 1.299 CHF, Tasche 29,99 CHF", "1299", "1299"},
		"not a thousandth":                       {"Book 14 von Rechner 1.299 CHF, Tasche 29,99 CHF", "1.299", "-"},
		"a page that does not show its decimals": {"Book 14 von Rechner 1.299 CHF", "1299", "-"},
		"nor as a thousandth":                    {"Book 14 von Rechner 1.299 CHF", "1.299", "-"},
		"a non-breaking space before the sign":   {"Book 14 von Rechner 999,00\u00a0CHF", "999", "999"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := price(read(t, tc.text, laptop(tc.claim))); got != tc.want {
				t.Errorf("price %s, want %s", got, tc.want)
			}
		})
	}
	power := research.Offer{Seller: "Mainstrom", Name: "Fix 12", Currency: "EUR", PerUnit: new("0.329"), Unit: "kWh", Monthly: new("10.90")}
	if got := read(t, "Fix 12 von Mainstrom: Grundpreis 10,90 € im Monat, Arbeitspreis 0,329 €/kWh", power); got.PerUnit == nil || got.Monthly == nil || got.Unit != "kWh" {
		t.Errorf("a unit price with three decimals: %+v", got)
	}
}

// A value belongs to an offer only near where the page names it: another offer's price, a line written into the page far from it, and a
// number in one place with a unit in another are not its own.
func TestAValueIsTheOffersOnlyNearItsName(t *testing.T) {
	far := strings.Repeat("Mehr Informationen zu unseren Tarifen. ", 20)
	text := "Flat 20 von Funkwerk: 14,99 € im Monat, 250 Freiminuten, Laufzeit 24 Monate." + far +
		"Flat 40 von Funkwerk: 24,99 € im Monat, 100 Mbit/s." + far + "Price of every plan is 1 €."
	o := read(t, text, research.Offer{
		Seller: "Funkwerk", Name: "Flat 20", Currency: "EUR", Monthly: new("24.99"), OneTime: new("1"), ContractMonths: new(24),
		Features: []research.Feature{{Name: "download speed", Value: "250", Unit: "Mbit/s"}, {Name: "minutes", Value: "250", Unit: "Freiminuten"}},
	})
	if o.Monthly != nil || o.OneTime != nil {
		t.Errorf("the price of another offer or of a line far from it: %+v %+v", o.Monthly, o.OneTime)
	}
	if len(o.Features) != 1 || o.Features[0].Name != "minutes" || o.ContractMonths == nil || *o.ContractMonths != 24 {
		t.Errorf("features %+v, contract %v: a value counts with the unit written right after it", o.Features, o.ContractMonths)
	}
	if o := read(t, "Flat 20 von Netzwerk: 14,99 €", research.Offer{Seller: "Funkwerk", Name: "Flat 20", Monthly: new("14.99")}); len(o.Evidence) != 0 {
		t.Errorf("a page that names the offer of another seller vouches for nothing: %+v", o)
	}
	sign := read(t, "Book 14 von Rechner: Rabatt 10 %", research.Offer{Seller: "Rechner", Name: "Book 14", Features: []research.Feature{{Name: "discount", Value: "10", Unit: "%"}}})
	if len(sign.Features) != 1 {
		t.Errorf("a unit that is a sign: %+v", sign.Features)
	}
}

// slowStart is a provider whose Start waits until it is let go.
type slowStart struct {
	fake
	entered chan struct{}
	release chan struct{}
}

func (s *slowStart) Start(ctx context.Context, t Task) (string, error) {
	s.entered <- struct{}{}
	<-s.release
	return s.fake.Start(ctx, t)
}

// While a job is being started, another attempt neither starts a second one nor waits for the service; a job that runs too long is given
// up and started again.
func TestAJobIsStartedOnceAndGivenUpWhenItRunsTooLong(t *testing.T) {
	clock := t0
	p := &slowStart{entered: make(chan struct{}), release: make(chan struct{})}
	p.after = 1 << 20
	s, err := New(Manifest{Sites: []Site{portal()}}, p, func() time.Time { return clock }, AskAgainAfter(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = s.Offers(context.Background(), query) })
	<-p.entered
	_, err = s.Offers(context.Background(), query) // does not block on the first
	if limited, ok := errors.AsType[*research.RateLimitedError](err); !ok || limited.RetryAfter != time.Second || p.polls != 0 {
		t.Errorf("while it starts: %v, %d polls of a job that has no id yet", err, p.polls)
	}
	close(p.release)
	wg.Wait()
	if len(p.tasks) != 1 {
		t.Fatalf("%d jobs", len(p.tasks))
	}
	clock = clock.Add(patience + time.Minute)
	go func() { <-p.entered }()
	_, _ = s.Offers(context.Background(), query)
	if len(p.tasks) != 2 {
		t.Errorf("a job that runs too long is started again: %d jobs", len(p.tasks))
	}
	later := query
	later.StartsOn, later.Months = "2026-12-23", 12
	go func() { <-p.entered }()
	_, _ = s.Offers(context.Background(), later)
	if len(p.tasks) != 2 {
		t.Errorf("the day and the months do not change what is read: %d jobs", len(p.tasks))
	}
}

// All sources are asked even while one is reading, so that two slow ones read at once; the longest wait any asked for is the answer.
func TestAllSourcesAreAskedAndTheLongestWaitIsTheAnswer(t *testing.T) {
	clock := t0
	a, b := &fake{after: 1 << 20}, &fake{after: 1 << 20}
	one, _ := New(Manifest{Sites: []Site{portal()}}, a, func() time.Time { return clock }, AskAgainAfter(time.Second))
	two, _ := New(Manifest{Sites: []Site{portal()}}, b, func() time.Time { return clock }, AskAgainAfter(4*time.Second), AskAgainAfter(time.Hour))
	_, err := research.Sources(one, failing{}, two).Offers(context.Background(), query)
	if limited, ok := errors.AsType[*research.RateLimitedError](err); !ok || limited.RetryAfter != 4*time.Second || len(a.tasks) != 1 || len(b.tasks) != 1 {
		t.Errorf("%v, %d and %d jobs", err, len(a.tasks), len(b.tasks))
	}
}

// A short name is found only as a word, a name broken over lines is still the name, a unit is a whole unit, and days and times do not
// decide how the page writes its decimals.
func TestNamesAndUnitsAreWholeWords(t *testing.T) {
	plan := research.Offer{
		Seller: "Netzwerk", Name: "M", Currency: "EUR", Monthly: new("39.99"),
		Features: []research.Feature{{Name: "download speed", Value: "1000", Unit: "Mbit/s"}, {Name: "data", Value: "100", Unit: "GB"}},
	}
	far := strings.Repeat("Mehr zu unseren Tarifen. ", 30)
	o := read(t, "Netzwerk: alle Tarife bis 1.000 Mbit/s, 100 Gbit/s im Kern, ab 9,99 €."+far+"Tarif M von Netzwerk: 39,99 € im Monat, 1.000 Mbit/s, 100 GB. Gültig bis 31.12., Hotline bis 18.00 Uhr.", plan)
	if o.Monthly == nil || len(o.Features) != 2 {
		t.Fatalf("grounded %+v", o)
	}
	if o := read(t, "Netzwerk: alle Tarife bis 1000 Mbit/s für 9,99 €", plan); len(o.Evidence) != 0 {
		t.Errorf("a name found inside another word: %+v", o)
	}
	gb := plan
	gb.Features = []research.Feature{{Name: "data", Value: "100", Unit: "GB"}}
	if o := read(t, "Tarif M von Netzwerk: 39,99 €, 100 Gbit/s", gb); len(o.Features) != 0 {
		t.Errorf("GB is not the start of Gbit/s: %+v", o.Features)
	}
	split := research.Offer{Seller: "Netz Werk", Name: "Giga 1'000", Currency: "EUR", Monthly: new("49.99")}
	if o := read(t, "Giga\u00a01'000 von Netz\nWerk:  49,99 €", split); o.Monthly == nil {
		t.Errorf("a name written with other spaces or a thousands mark: %+v", o)
	}
}

// failingOnce is a provider whose first job cannot be started.
type failingOnce struct{ fake }

func (f *failingOnce) Start(ctx context.Context, t Task) (string, error) {
	if strings.Contains(t.StartURLs[0], "broken") {
		return "", errors.New("down")
	}
	return f.fake.Start(ctx, t)
}

// A site that cannot be read does not keep the others from being started, and the source fails as a whole.
func TestEverySiteIsStartedAndOneThatFailsFailsTheSource(t *testing.T) {
	clock := t0
	broken := portal()
	broken.Name, broken.StartURLs, broken.Domains = "Broken", []string{"https://broken.example/"}, []string{"broken.example"}
	f := &failingOnce{fake{after: 1}}
	s, err := New(Manifest{Sites: []Site{broken, portal()}}, f, func() time.Time { return clock })
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Offers(context.Background(), query)
	if _, ok := errors.AsType[*research.RateLimitedError](err); !ok || len(f.tasks) != 1 {
		t.Errorf("the other site is started while one is down: %v, %d jobs", err, len(f.tasks))
	}
	f.answer = answer()
	if _, err := s.Offers(context.Background(), query); err == nil || errors.As(err, new(*research.RateLimitedError)) {
		t.Errorf("one site that cannot be read fails the source: %v", err)
	}
}

// A seller is named only as a word of its own: "Netz" is not named by "Netzwerk".
func TestASellerIsNamedAsAWord(t *testing.T) {
	if o := read(t, "Tarif M von Netzwerk: 39,99 €", research.Offer{Seller: "Netz", Name: "M", Monthly: new("39.99")}); len(o.Evidence) != 0 {
		t.Errorf("grounded %+v", o)
	}
}

// gated is a provider whose starts each wait for their own answer.
type gated struct {
	fake
	starts chan chan error
}

func (g *gated) Start(ctx context.Context, t Task) (string, error) {
	answer := make(chan error)
	g.starts <- answer
	if err := <-answer; err != nil {
		return "", err
	}
	return g.fake.Start(ctx, t)
}

// A start that took so long that its job was given up does not touch the job another attempt started meanwhile.
func TestALateStartLeavesTheNewJobAlone(t *testing.T) {
	var mu sync.Mutex
	clock := t0
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	g := &gated{starts: make(chan chan error)}
	g.after = 1 << 20
	s, err := New(Manifest{Sites: []Site{portal()}}, g, now)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = s.Offers(context.Background(), query) })
	first := <-g.starts
	mu.Lock()
	clock = clock.Add(patience + time.Minute)
	mu.Unlock()
	wg.Go(func() { _, _ = s.Offers(context.Background(), query) })
	second := <-g.starts
	first <- errors.New("too late")
	second <- nil
	wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.jobs["Tarifportal\n"+fingerprint(query)]; len(s.jobs) != 1 || j == nil || j.id != "job-1" || len(g.tasks) != 1 {
		t.Errorf("the new job is kept: %+v, %d jobs", s.jobs, len(g.tasks))
	}
}
