// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package telephony

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
)

const catalogLimit = 1 << 20

var (
	idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	// A PICS id is the table and the item as printed, with the direction when the
	// table has one, like "A.79/4.14/sending".
	picsPattern    = regexp.MustCompile(`^[A-Z0-9][A-Za-z0-9./-]{0,63}$`)
	purposePattern = regexp.MustCompile(`^[A-Z0-9_]{1,64}$`)
	issuePattern   = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9-]+#[1-9]\d*$`)
	clausePattern  = regexp.MustCompile(`^[0-9A-Z][0-9A-Za-z. ]{0,39}$`)
	assertsPattern = regexp.MustCompile(`^[^\x00-\x1f]{10,300}$`)
)

// SourceState says whether somebody has read the named version of a source.
type SourceState string

const (
	SourceRead       SourceState = "read"
	SourceUnverified SourceState = "unverified"
)

// Environment says where a run was made.
type Environment string

const (
	Standalone Environment = "standalone"
	NativeLab  Environment = "native-lab"
	IMSLab     Environment = "ims-lab"
	Operator   Environment = "operator"
)

var environments = []Environment{Standalone, NativeLab, IMSLab, Operator}

// Level says how strongly a profile asks for a case.
type Level string

const (
	Mandatory   Level = "mandatory"
	Recommended Level = "recommended"
	Optional    Level = "optional"
)

// Observer says where the result of a case can be seen. The product forwards
// messages between two peers. In a call over a phone core the two phones see it.
type Observer string

const (
	// ObserverSender is the peer that sent the message and reads what returns.
	ObserverSender Observer = "sender"
	// ObserverNextHop is the peer that receives what the product forwards.
	ObserverNextHop Observer = "next-hop"
	// ObserverAddressedPeer is the peer at the address that the message itself names, which need not be the configured next hop.
	ObserverAddressedPeer Observer = "addressed-peer"
	// ObserverBoth means that the case needs both peers.
	ObserverBoth Observer = "both"
	// ObserverCallingPhone is the phone that starts the call.
	ObserverCallingPhone Observer = "calling-phone"
	// ObserverCalledPhone is the phone that is called.
	ObserverCalledPhone Observer = "called-phone"
	// ObserverBothPhones means that the case needs both phones.
	ObserverBothPhones Observer = "both-phones"
	// ObserverProductLog means that only the log of the product shows it.
	ObserverProductLog Observer = "product-log"
)

var observers = []Observer{
	ObserverSender, ObserverNextHop, ObserverAddressedPeer, ObserverBoth,
	ObserverCallingPhone, ObserverCalledPhone, ObserverBothPhones, ObserverProductLog,
}

// ExclusionReason says why an ETSI test purpose has no case.
type ExclusionReason string

const (
	// ExcludedVoid marks a purpose that its own document declares void.
	ExcludedVoid ExclusionReason = "void"
	// ExcludedPICS marks a purpose that needs a PICS item the product does not declare.
	ExcludedPICS ExclusionReason = "pics"
)

// PICSStatus says how the standard itself marks a PICS item.
type PICSStatus string

const (
	PICSMandatory PICSStatus = "mandatory"
	PICSOptional  PICSStatus = "optional"
)

// Catalog lists the cases that the compatibility profiles ask for. Every case
// applies. Only an exclusion can leave an ETSI test purpose out.
type Catalog struct {
	Version    int               `json:"version"`
	Sources    []Source          `json:"sources"`
	Profiles   []CatalogProfile  `json:"profiles"`
	PICS       []PICSItem        `json:"pics,omitempty"`
	Cases      []CatalogCase     `json:"cases"`
	Excluded   []ExcludedPurpose `json:"excluded,omitempty"`
	Deviations []Deviation       `json:"deviations,omitempty"`
}

// Source is one version of a document that cases are taken from.
type Source struct {
	ID       string      `json:"id"`
	Document string      `json:"document"`
	Version  string      `json:"version"`
	State    SourceState `json:"state"`
}

// CatalogProfile is a compatibility profile and the environments it can be graded in.
type CatalogProfile struct {
	ID           string        `json:"id"`
	Environments []Environment `json:"environments"`
}

// PICSItem is one statement about what the product implements. Declared is a
// pointer so that a missing answer is refused and not read as "no".
type PICSItem struct {
	ID       string     `json:"id"`
	Status   PICSStatus `json:"status"`
	Source   string     `json:"source"`
	Declared *bool      `json:"declared,omitempty"`
}

// CatalogCase is one case of one profile. Asserts says in one sentence what has to
// be observed.
type CatalogCase struct {
	ID          string   `json:"id"`
	Profile     string   `json:"profile"`
	Level       Level    `json:"level"`
	Source      string   `json:"source"`
	Clause      string   `json:"clause"`
	Asserts     string   `json:"asserts"`
	Observer    Observer `json:"observer"`
	ETSIPurpose string   `json:"etsi_purpose,omitempty"`
}

// ExcludedPurpose is an ETSI test purpose without a case. PICS names an item that
// is not declared and that the standard marks as optional. A mandatory item that is
// not declared is a gap of the product and excludes nothing. A void purpose names
// no item.
//
// An exclusion makes a profile ask for less. So its own source and the source of
// its PICS item must have been read.
//
// One item is enough for a purpose with the condition "A and B": it does not apply
// as soon as one of them is not declared. For "A or B" every item would have to be
// undeclared, and an exclusion cannot say that. The proxy group of the standard
// needs no such exclusion: its purpose with that condition, RS_V_006, is a case.
type ExcludedPurpose struct {
	Purpose string          `json:"purpose"`
	Reason  ExclusionReason `json:"reason"`
	Source  string          `json:"source"`
	PICS    string          `json:"pics,omitempty"`
}

// Deviation is a known failure of a mandatory case. Only a failure with exactly
// this observation is the known one.
type Deviation struct {
	Case        string `json:"case"`
	Clause      string `json:"clause"`
	Issue       string `json:"issue"`
	Observation string `json:"observation"`
}

// ReadCatalog decodes and validates one catalog.
func ReadCatalog(r io.Reader) (Catalog, error) {
	var catalog Catalog
	if err := readStrict(r, catalogLimit, &catalog); err != nil {
		return Catalog{}, fmt.Errorf("read telephony catalog: %w", err)
	}
	if err := catalog.validate(); err != nil {
		return Catalog{}, err
	}
	return catalog, nil
}

func (c Catalog) validate() error {
	if err := c.check(); err != nil {
		return fmt.Errorf("invalid telephony catalog: %w", err)
	}
	return nil
}

func (c Catalog) check() error {
	if c.Version < 1 {
		return errors.New("version must be a positive number")
	}
	seen := make(map[string]bool)
	for _, source := range c.Sources {
		if err := addID(seen, "source", idPattern, source.ID); err != nil {
			return err
		}
		if source.Document == "" || source.Version == "" {
			return fmt.Errorf("source %q needs a document and a version", source.ID)
		}
		if source.State != SourceRead && source.State != SourceUnverified {
			return fmt.Errorf("source %q has the unknown state %q", source.ID, source.State)
		}
	}
	profiles := make(map[string]bool)
	for _, profile := range c.Profiles {
		if err := addID(profiles, "profile", idPattern, profile.ID); err != nil {
			return err
		}
		if len(profile.Environments) == 0 {
			return fmt.Errorf("profile %q allows no environment", profile.ID)
		}
		for _, environment := range profile.Environments {
			if !slices.Contains(environments, environment) {
				return fmt.Errorf("profile %q allows the unknown environment %q", profile.ID, environment)
			}
		}
	}
	sources := c.sourceStates()
	purposes := make(map[string]bool)
	levels, err := c.checkCases(sources, profiles, purposes)
	if err != nil {
		return err
	}
	if err := c.checkExclusions(sources, purposes); err != nil {
		return err
	}
	return c.checkDeviations(levels)
}

func (c Catalog) sourceStates() map[string]SourceState {
	states := make(map[string]SourceState)
	for _, source := range c.Sources {
		states[source.ID] = source.State
	}
	return states
}

// checkCases returns the level of each case and adds the used ETSI purposes to purposes.
func (c Catalog) checkCases(sources map[string]SourceState, profiles, purposes map[string]bool) (map[string]Level, error) {
	seen := make(map[string]bool)
	levels := make(map[string]Level)
	graded := make(map[string]bool)
	for _, item := range c.Cases {
		if err := addID(seen, "case", idPattern, item.ID); err != nil {
			return nil, err
		}
		switch item.Level {
		case Mandatory:
			graded[item.Profile] = true
		case Recommended, Optional:
		default:
			return nil, fmt.Errorf("case %q has the unknown level %q", item.ID, item.Level)
		}
		levels[item.ID] = item.Level
		if !profiles[item.Profile] {
			return nil, fmt.Errorf("case %q names the unknown profile %q", item.ID, item.Profile)
		}
		if _, known := sources[item.Source]; !known {
			return nil, fmt.Errorf("case %q names the unknown source %q", item.ID, item.Source)
		}
		if !clausePattern.MatchString(item.Clause) {
			return nil, fmt.Errorf("case %q has the invalid clause %q", item.ID, item.Clause)
		}
		if !assertsPattern.MatchString(item.Asserts) {
			return nil, fmt.Errorf("case %q has an invalid assertion", item.ID)
		}
		if !slices.Contains(observers, item.Observer) {
			return nil, fmt.Errorf("case %q has the unknown observer %q", item.ID, item.Observer)
		}
		if item.ETSIPurpose != "" {
			if err := addPurpose(purposes, item.ETSIPurpose); err != nil {
				return nil, err
			}
		}
	}
	for _, profile := range c.Profiles {
		if !graded[profile.ID] {
			return nil, fmt.Errorf("profile %q has no mandatory case", profile.ID)
		}
	}
	return levels, nil
}

func (c Catalog) checkExclusions(sources map[string]SourceState, purposes map[string]bool) error {
	seen := make(map[string]bool)
	items := make(map[string]PICSItem)
	for _, item := range c.PICS {
		if err := addID(seen, "PICS item", picsPattern, item.ID); err != nil {
			return err
		}
		if item.Declared == nil {
			return fmt.Errorf("PICS item %q does not say whether it is declared", item.ID)
		}
		if item.Status != PICSMandatory && item.Status != PICSOptional {
			return fmt.Errorf("PICS item %q has the unknown status %q", item.ID, item.Status)
		}
		if _, known := sources[item.Source]; !known {
			return fmt.Errorf("PICS item %q names the unknown source %q", item.ID, item.Source)
		}
		items[item.ID] = item
	}
	for _, exclusion := range c.Excluded {
		if err := addPurpose(purposes, exclusion.Purpose); err != nil {
			return err
		}
		state, known := sources[exclusion.Source]
		if !known {
			return fmt.Errorf("excluded ETSI purpose %q names the unknown source %q", exclusion.Purpose, exclusion.Source)
		}
		if state != SourceRead {
			return fmt.Errorf("ETSI purpose %q is excluded, but nobody has read its source %q", exclusion.Purpose, exclusion.Source)
		}
		switch exclusion.Reason {
		case ExcludedVoid:
			if exclusion.PICS != "" {
				return fmt.Errorf("void ETSI purpose %q must not name a PICS item", exclusion.Purpose)
			}
		case ExcludedPICS:
			item, known := items[exclusion.PICS]
			if !known {
				return fmt.Errorf("excluded ETSI purpose %q names the unknown PICS item %q", exclusion.Purpose, exclusion.PICS)
			}
			if *item.Declared {
				return fmt.Errorf("ETSI purpose %q is excluded, but PICS item %q is declared", exclusion.Purpose, exclusion.PICS)
			}
			if item.Status != PICSOptional {
				return fmt.Errorf("ETSI purpose %q is excluded, but PICS item %q is mandatory in the standard", exclusion.Purpose, exclusion.PICS)
			}
			if sources[item.Source] != SourceRead {
				return fmt.Errorf("ETSI purpose %q is excluded, but nobody has read the source %q of PICS item %q", exclusion.Purpose, item.Source, exclusion.PICS)
			}
		default:
			return fmt.Errorf("ETSI purpose %q has the unknown exclusion reason %q", exclusion.Purpose, exclusion.Reason)
		}
	}
	return nil
}

func (c Catalog) checkDeviations(levels map[string]Level) error {
	seen := make(map[string]bool)
	for _, deviation := range c.Deviations {
		level, known := levels[deviation.Case]
		switch {
		case !known:
			return fmt.Errorf("deviation names the unknown case %q", deviation.Case)
		case level != Mandatory:
			return fmt.Errorf("deviation names case %q, which is not mandatory", deviation.Case)
		case seen[deviation.Case]:
			return fmt.Errorf("case %q has more than one deviation", deviation.Case)
		case !clausePattern.MatchString(deviation.Clause):
			return fmt.Errorf("deviation of case %q has the invalid clause %q", deviation.Case, deviation.Clause)
		case !issuePattern.MatchString(deviation.Issue):
			return fmt.Errorf("deviation of case %q has the invalid issue %q", deviation.Case, deviation.Issue)
		case !idPattern.MatchString(deviation.Observation):
			return fmt.Errorf("deviation of case %q has the invalid observation %q", deviation.Case, deviation.Observation)
		case deviation.Observation == conflictingObservation:
			return fmt.Errorf("deviation of case %q uses the reserved observation %q", deviation.Case, deviation.Observation)
		}
		seen[deviation.Case] = true
	}
	return nil
}

func addID(seen map[string]bool, kind string, pattern *regexp.Regexp, id string) error {
	if !pattern.MatchString(id) {
		return fmt.Errorf("invalid %s id %q", kind, id)
	}
	if seen[id] {
		return fmt.Errorf("duplicate %s id %q", kind, id)
	}
	seen[id] = true
	return nil
}

func addPurpose(seen map[string]bool, purpose string) error {
	if !purposePattern.MatchString(purpose) {
		return fmt.Errorf("invalid ETSI purpose %q", purpose)
	}
	if seen[purpose] {
		return fmt.Errorf("ETSI purpose %q is used more than once", purpose)
	}
	seen[purpose] = true
	return nil
}
