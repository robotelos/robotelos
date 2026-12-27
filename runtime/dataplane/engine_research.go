// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/calendarhttp"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/documenthttp"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/drafthttp"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/offerhttp"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/perplexity"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/photohttp"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/venuehttp"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// The settings of web.search and offers.compare (robotelos/robotelos#779), of restaurant.search (robotelos/robotelos#781) and of
// documents.dates and documents.correct (robotelos/robotelos#785), and of photos.read, drafts.write, calendar.busy and appointment.record (robotelos/robotelos#787). A key is read from a file at start, stays in the process and
// goes to its source only: no model, no client and no record sees it.
const (
	// envEngineWebSearch names the search service ("perplexity"); empty offers no web.search.
	envEngineWebSearch        = "ROBOTELOS_ENGINE_WEB_SEARCH"
	envEngineWebSearchURL     = "ROBOTELOS_ENGINE_WEB_SEARCH_URL" // instead of the service's own address
	envEngineWebSearchKeyFile = "ROBOTELOS_ENGINE_WEB_SEARCH_KEY_FILE"
	// envEngineOffersURL is a service that speaks the contract of package offerhttp; empty offers no offers.compare.
	envEngineOffersURL     = "ROBOTELOS_ENGINE_OFFERS_URL"
	envEngineOffersKeyFile = "ROBOTELOS_ENGINE_OFFERS_KEY_FILE"
	// envEngineVenuesURL is a service that speaks the contract of package venuehttp; empty offers no restaurant.search.
	envEngineVenuesURL     = "ROBOTELOS_ENGINE_VENUES_URL"
	envEngineVenuesKeyFile = "ROBOTELOS_ENGINE_VENUES_KEY_FILE"
	// envEngineDocumentsURL is a service that speaks the contract of package documenthttp; empty offers neither documents.dates nor documents.correct.
	envEngineDocumentsURL     = "ROBOTELOS_ENGINE_DOCUMENTS_URL"
	envEngineDocumentsKeyFile = "ROBOTELOS_ENGINE_DOCUMENTS_KEY_FILE"
	// envEnginePhotosURL is a service that speaks the contract of package photohttp; empty offers no photos.read (ADR 0057).
	envEnginePhotosURL     = "ROBOTELOS_ENGINE_PHOTOS_URL"
	envEnginePhotosKeyFile = "ROBOTELOS_ENGINE_PHOTOS_KEY_FILE"
	// envEngineDraftsURL is a service that speaks the contract of package drafthttp; empty offers no drafts.write (ADR 0057).
	envEngineDraftsURL     = "ROBOTELOS_ENGINE_DRAFTS_URL"
	envEngineDraftsKeyFile = "ROBOTELOS_ENGINE_DRAFTS_KEY_FILE"
	// envEngineCalendarURL is a service that speaks the contract of package calendarhttp; empty offers neither calendar.busy nor
	// appointment.record (ADR 0057).
	envEngineCalendarURL     = "ROBOTELOS_ENGINE_CALENDAR_URL"
	envEngineCalendarKeyFile = "ROBOTELOS_ENGINE_CALENDAR_KEY_FILE"
	// The most requests of one task, and of one account within 24 hours, attempts included; empty selects the defaults.
	envEngineResearchPerRun     = "ROBOTELOS_ENGINE_RESEARCH_MAX_PER_RUN"
	envEngineResearchPerAccount = "ROBOTELOS_ENGINE_RESEARCH_MAX_PER_ACCOUNT_DAY"
)

const webSearchPerplexity = "perplexity"

// photoTimeout bounds one request to the photo reader: a vision model reading a photo of up to the message limit takes longer than a
// search. A model writing a message takes as long.
const (
	photoTimeout = 30 * time.Second
	draftTimeout = 30 * time.Second
)

// ResearchConfig is the sources of research and their limits.
type ResearchConfig struct {
	WebSearch, WebSearchURL string
	WebSearchKey            research.Secret
	OffersURL               string
	OffersKey               research.Secret
	VenuesURL               string
	VenuesKey               research.Secret
	DocumentsURL            string
	DocumentsKey            research.Secret
	PhotosURL               string
	PhotosKey               research.Secret
	DraftsURL               string
	DraftsKey               research.Secret
	CalendarURL             string
	CalendarKey             research.Secret
	PerRun, PerAccountDay   int
}

// loadEngineResearch reads the settings into cfg and adds every problem to problems. No problem holds a key.
func loadEngineResearch(getenv func(string) string, cfg *EngineConfig, problems []string) []string {
	r := &cfg.Research
	get := func(key string) string { return strings.TrimSpace(getenv(key)) }
	secret := func(key string) research.Secret {
		file := get(key)
		if file == "" {
			return ""
		}
		raw, err := os.ReadFile(file)
		s := strings.TrimSpace(string(raw))
		if err != nil || s == "" || strings.ContainsAny(s, " \t\r\n") {
			problems = append(problems, key+" must name a readable file that holds one key")
		}
		return research.Secret(s)
	}
	count := func(key string) int {
		v := get(key)
		if v == "" {
			return 0
		}
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			problems = append(problems, key+" must be a positive number of requests")
		}
		return max(n, 0)
	}
	r.WebSearch, r.WebSearchURL, r.WebSearchKey = get(envEngineWebSearch), get(envEngineWebSearchURL), secret(envEngineWebSearchKeyFile)
	r.OffersURL, r.OffersKey = get(envEngineOffersURL), secret(envEngineOffersKeyFile)
	r.VenuesURL, r.VenuesKey = get(envEngineVenuesURL), secret(envEngineVenuesKeyFile)
	r.DocumentsURL, r.DocumentsKey = get(envEngineDocumentsURL), secret(envEngineDocumentsKeyFile)
	r.PhotosURL, r.PhotosKey = get(envEnginePhotosURL), secret(envEnginePhotosKeyFile)
	r.DraftsURL, r.DraftsKey = get(envEngineDraftsURL), secret(envEngineDraftsKeyFile)
	r.CalendarURL, r.CalendarKey = get(envEngineCalendarURL), secret(envEngineCalendarKeyFile)
	r.PerRun, r.PerAccountDay = count(envEngineResearchPerRun), count(envEngineResearchPerAccount)
	switch r.WebSearch {
	case "":
		if r.WebSearchURL != "" || get(envEngineWebSearchKeyFile) != "" {
			problems = append(problems, envEngineWebSearchURL+" and "+envEngineWebSearchKeyFile+" need "+envEngineWebSearch)
		}
	case webSearchPerplexity:
		if get(envEngineWebSearchKeyFile) == "" {
			problems = append(problems, envEngineWebSearch+"="+webSearchPerplexity+" needs "+envEngineWebSearchKeyFile)
		}
		if _, err := perplexity.New(r.WebSearchURL, "", nil); err != nil {
			problems = append(problems, envEngineWebSearchURL+": "+err.Error())
		}
	default:
		problems = append(problems, envEngineWebSearch+" must be "+webSearchPerplexity)
	}
	if r.OffersURL == "" {
		if get(envEngineOffersKeyFile) != "" {
			problems = append(problems, envEngineOffersKeyFile+" needs "+envEngineOffersURL)
		}
	} else if _, err := offerhttp.New(r.OffersURL, "", nil); err != nil {
		problems = append(problems, envEngineOffersURL+": "+err.Error())
	}
	if r.VenuesURL == "" {
		if get(envEngineVenuesKeyFile) != "" {
			problems = append(problems, envEngineVenuesKeyFile+" needs "+envEngineVenuesURL)
		}
	} else if _, err := venuehttp.New(r.VenuesURL, "", nil); err != nil {
		problems = append(problems, envEngineVenuesURL+": "+err.Error())
	}
	if r.DocumentsURL == "" {
		if get(envEngineDocumentsKeyFile) != "" {
			problems = append(problems, envEngineDocumentsKeyFile+" needs "+envEngineDocumentsURL)
		}
	} else if _, err := documenthttp.New(r.DocumentsURL, "", nil); err != nil {
		problems = append(problems, envEngineDocumentsURL+": "+err.Error())
	}
	if r.PhotosURL == "" {
		if get(envEnginePhotosKeyFile) != "" {
			problems = append(problems, envEnginePhotosKeyFile+" needs "+envEnginePhotosURL)
		}
	} else if _, err := photohttp.New(r.PhotosURL, "", nil); err != nil {
		problems = append(problems, envEnginePhotosURL+": "+err.Error())
	}
	if r.DraftsURL == "" {
		if get(envEngineDraftsKeyFile) != "" {
			problems = append(problems, envEngineDraftsKeyFile+" needs "+envEngineDraftsURL)
		}
	} else if _, err := drafthttp.New(r.DraftsURL, "", nil); err != nil {
		problems = append(problems, envEngineDraftsURL+": "+err.Error())
	}
	if r.CalendarURL == "" {
		if get(envEngineCalendarKeyFile) != "" {
			problems = append(problems, envEngineCalendarKeyFile+" needs "+envEngineCalendarURL)
		}
	} else if _, err := calendarhttp.New(r.CalendarURL, "", nil); err != nil {
		problems = append(problems, envEngineCalendarURL+": "+err.Error())
	}
	return problems
}

// researchProviders builds the providers of the configured sources, by capability; none without a source.
func researchProviders(cfg EngineConfig, db *sql.DB, logger *slog.Logger) (map[string]engine.Provider, error) {
	r := cfg.Research
	out := map[string]engine.Provider{}
	if r.WebSearch == "" && r.OffersURL == "" && r.VenuesURL == "" && r.DocumentsURL == "" && r.PhotosURL == "" && r.DraftsURL == "" && r.CalendarURL == "" {
		return out, nil
	}
	budget, err := research.NewLedgerBudget(db, r.PerRun, r.PerAccountDay)
	if err != nil {
		return nil, fmt.Errorf("research: %w", err)
	}
	if r.WebSearch != "" {
		if r.WebSearch != webSearchPerplexity {
			return nil, errors.New("research: unknown search service")
		}
		search, err := perplexity.New(r.WebSearchURL, r.WebSearchKey, nil)
		if err != nil {
			return nil, fmt.Errorf("web search: %w", err)
		}
		web, err := research.NewWeb(search, research.Config{Source: r.WebSearch, Budget: budget, CostMicros: perplexity.CostMicros, Telemetry: cfg.Models.Telemetry, Logger: logger})
		if err != nil {
			return nil, fmt.Errorf("web search: %w", err)
		}
		out[capabilities.WebSearch] = web
	}
	if r.OffersURL != "" {
		zone, err := time.LoadLocation(cfg.Zone)
		if err != nil {
			return nil, fmt.Errorf("offers: %w", err)
		}
		source, err := offerhttp.New(r.OffersURL, r.OffersKey, nil)
		if err != nil {
			return nil, fmt.Errorf("offers: %w", err)
		}
		offers, err := research.NewOffers(source, zone, research.Config{Source: "offers", Budget: budget, Telemetry: cfg.Models.Telemetry, Logger: logger})
		if err != nil {
			return nil, fmt.Errorf("offers: %w", err)
		}
		out[capabilities.OffersCompare] = offers
	}
	if r.VenuesURL != "" {
		zone, err := time.LoadLocation(cfg.Zone)
		if err != nil {
			return nil, fmt.Errorf("venues: %w", err)
		}
		source, err := venuehttp.New(r.VenuesURL, r.VenuesKey, nil)
		if err != nil {
			return nil, fmt.Errorf("venues: %w", err)
		}
		venues, err := research.NewVenues(source, zone, research.Config{Source: "venues", Budget: budget, Telemetry: cfg.Models.Telemetry, Logger: logger})
		if err != nil {
			return nil, fmt.Errorf("venues: %w", err)
		}
		out[capabilities.RestaurantSearch] = venues
	}
	if r.DocumentsURL != "" {
		zone, err := time.LoadLocation(cfg.Zone)
		if err != nil {
			return nil, fmt.Errorf("documents: %w", err)
		}
		source, err := documenthttp.New(r.DocumentsURL, r.DocumentsKey, nil)
		if err != nil {
			return nil, fmt.Errorf("documents: %w", err)
		}
		documents, err := research.NewDocuments(source, zone, research.Config{Source: "documents", Budget: budget, Telemetry: cfg.Models.Telemetry, Logger: logger})
		if err != nil {
			return nil, fmt.Errorf("documents: %w", err)
		}
		out[capabilities.DocumentsDates] = documents
		corrections, err := research.NewCorrections(source, zone)
		if err != nil {
			return nil, fmt.Errorf("documents: %w", err)
		}
		out[capabilities.DocumentsCorrect] = corrections
	}
	if r.PhotosURL != "" {
		reader, err := photohttp.New(r.PhotosURL, r.PhotosKey, nil)
		if err != nil {
			return nil, fmt.Errorf("photos: %w", err)
		}
		// Where a conversation's photos are found is set by the engine role, which builds the conversation store.
		photos, err := research.NewPhotos(reader, research.Config{Source: "photos", Budget: budget, Timeout: photoTimeout, Telemetry: cfg.Models.Telemetry, Logger: logger})
		if err != nil {
			return nil, fmt.Errorf("photos: %w", err)
		}
		out[capabilities.PhotosRead] = photos
	}
	if r.DraftsURL != "" {
		writer, err := drafthttp.New(r.DraftsURL, r.DraftsKey, nil)
		if err != nil {
			return nil, fmt.Errorf("drafts: %w", err)
		}
		drafts, err := research.NewDrafts(writer, research.Config{Source: "drafts", Budget: budget, Timeout: draftTimeout, Telemetry: cfg.Models.Telemetry, Logger: logger})
		if err != nil {
			return nil, fmt.Errorf("drafts: %w", err)
		}
		out[capabilities.DraftsWrite] = drafts
	}
	if r.CalendarURL != "" {
		calendar, err := calendarhttp.New(r.CalendarURL, r.CalendarKey, nil)
		if err != nil {
			return nil, fmt.Errorf("calendar: %w", err)
		}
		zone, err := time.LoadLocation(cfg.Zone)
		if err != nil {
			return nil, fmt.Errorf("calendar: %w", err)
		}
		busy, err := research.NewBusy(calendar, zone)
		if err != nil {
			return nil, fmt.Errorf("calendar: %w", err)
		}
		appointments, err := research.NewAppointments(calendar, zone)
		if err != nil {
			return nil, fmt.Errorf("calendar: %w", err)
		}
		out[capabilities.CalendarBusy], out[capabilities.AppointmentRecord] = busy, appointments
	}
	return out, nil
}
