// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
)

// Values that no log or problem may repeat.
const (
	secretPassword  = "pw-calls-4711"
	secretSweeper   = "pw-sweeper-4712"
	secretARI       = "pw-ari-4713"
	secretARIUser   = "ari-user-4714"
	secretInstall   = "labinstall"
	secretProvider  = "lab-asterisk"
	secretURLMarker = "db-host-4715"
)

func validSettings() map[string]string {
	return map[string]string{
		envDatabaseURL:        "postgres://calls:" + secretPassword + "@" + secretURLMarker + ":5432/robotelos",
		envSweeperDatabaseURL: "postgres://sweeper:" + secretSweeper + "@" + secretURLMarker + ":5432/robotelos",
		envInstallation:       secretInstall,
		envProvider:           secretProvider,
		envARIURL:             "http://127.0.0.1:8088/ari",
		envARIUser:            secretARIUser,
		envARIPassword:        secretARI,
		envLease:              "6s", envMargin: "1s", envCommand: "5s", envSettle: "5s", envLockTimeout: "10s", envRenew: "2s",
		envSweepEvery: "1s", envSweepParallel: "8", envSweepAttempt: "20s", envSweepRetryFirst: "1s", envSweepRetryMost: "30s",
		envSearchEvery: "10s", envSearchParallel: "2",
	}
}

func lookup(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestTheLabValuesAreAccepted(t *testing.T) {
	cfg, problems := loadConfig(lookup(validSettings()))
	if len(problems) != 0 {
		t.Fatalf("problems: %q", problems)
	}
	want := participationstore.Timing{Lease: 6 * time.Second, Margin: time.Second, Command: 5 * time.Second, Settle: 5 * time.Second, LockTimeout: 10 * time.Second}
	if cfg.timing != want || cfg.renew != 2*time.Second || cfg.sweepParallel != 8 || cfg.searchParallel != 2 ||
		cfg.sweepEvery != time.Second || cfg.searchEvery != 10*time.Second || cfg.healthListen != "127.0.0.1:8092" ||
		cfg.installation != secretInstall || cfg.provider != secretProvider {
		t.Errorf("config = %+v", cfg)
	}
}

func TestEverySettingIsRequiredExceptTheHealthAddress(t *testing.T) {
	for name := range validSettings() {
		t.Run(name, func(t *testing.T) {
			m := validSettings()
			delete(m, name)
			_, problems := loadConfig(lookup(m))
			if len(problems) == 0 || !strings.Contains(strings.Join(problems, "\n"), name) {
				t.Errorf("without %s: %q", name, problems)
			}
			m[name] = "  "
			if _, problems := loadConfig(lookup(m)); len(problems) == 0 {
				t.Errorf("blank %s is accepted", name)
			}
		})
	}
}

func TestEachWrongSettingIsOneProblemThatNamesItAndNoValue(t *testing.T) {
	wrong := map[string]string{
		envDatabaseURL:        "not a url " + secretPassword,
		envSweeperDatabaseURL: "://" + secretSweeper,
		envInstallation:       "Not_Valid " + secretPassword,
		envProvider:           strings.Repeat("p", 65),
		envARIURL:             "http://" + secretURLMarker + ":8088/ari", // plain http is only for the loopback
		envARIUser:            " ",
		envARIPassword:        " ",
		envLease:              "soon " + secretPassword, envMargin: "-1s", envCommand: "0", envSettle: "5", envLockTimeout: "x",
		envRenew:      "x",
		envSweepEvery: "x", envSweepParallel: "0", envSweepAttempt: "x", envSweepRetryFirst: "x", envSweepRetryMost: "x",
		envSearchEvery: "x", envSearchParallel: "1001",
		envHealthListen: "no port " + secretPassword,
	}
	for name, value := range wrong {
		t.Run(name, func(t *testing.T) {
			m := validSettings()
			m[name] = value
			_, problems := loadConfig(lookup(m))
			if len(problems) != 1 || !strings.HasPrefix(problems[0], name+" ") {
				t.Fatalf("problems: %q, want one that starts with %s", problems, name)
			}
			assertNoValue(t, strings.Join(problems, "\n"))
		})
	}
}

func assertNoValue(t *testing.T, text string) {
	t.Helper()
	for _, secret := range []string{secretPassword, secretSweeper, secretARI, secretARIUser, secretURLMarker} {
		if strings.Contains(text, secret) {
			t.Errorf("the output repeats a value (%q): %s", secret, text)
		}
	}
}

func TestAllProblemsComeAtOnce(t *testing.T) {
	m := map[string]string{envDatabaseURL: "x://", envHealthListen: "nope"}
	_, problems := loadConfig(lookup(m))
	named := map[string]bool{}
	for _, p := range problems {
		named[strings.Fields(p)[0]] = true
	}
	for name := range validSettings() {
		if !named[name] {
			t.Errorf("no problem for %s in %q", name, problems)
		}
	}
	if !named[envHealthListen] {
		t.Errorf("no problem for the health address in %q", problems)
	}
}

func TestTwoURLsWithOneUserAreRefused(t *testing.T) {
	m := validSettings()
	m[envSweeperDatabaseURL] = "postgres://calls:" + secretSweeper + "@" + secretURLMarker + ":5432/robotelos"
	_, problems := loadConfig(lookup(m))
	if len(problems) != 1 || !strings.HasPrefix(problems[0], envSweeperDatabaseURL+" ") || !strings.Contains(problems[0], "other user") {
		t.Fatalf("problems: %q", problems)
	}
	assertNoValue(t, problems[0])
}

func TestTheRenewalMustFitTheLeaseTwice(t *testing.T) {
	for renew, ok := range map[string]bool{"2s": true, "2500ms": true, "2501ms": false, "5s": false} {
		m := validSettings()
		m[envRenew] = renew
		_, problems := loadConfig(lookup(m))
		if (len(problems) == 0) != ok {
			t.Errorf("renew %s: problems %q, want accepted = %v", renew, problems, ok)
		}
		if !ok && (len(problems) != 1 || !strings.HasPrefix(problems[0], envRenew+" ")) {
			t.Errorf("renew %s: problems %q", renew, problems)
		}
	}
}

func TestTheHealthAddressCanBeSet(t *testing.T) {
	m := validSettings()
	m[envHealthListen] = " 127.0.0.1:9100 "
	cfg, problems := loadConfig(lookup(m))
	if len(problems) != 0 || cfg.healthListen != "127.0.0.1:9100" {
		t.Errorf("%q, %q", cfg.healthListen, problems)
	}
}

func TestEverySettingHasADocumentedName(t *testing.T) {
	names := slices.Sorted(maps.Keys(validSettings()))
	for _, name := range names {
		if !strings.HasPrefix(name, "ROBOTELOS_PARTICIPATION_") {
			t.Errorf("%s has no prefix", name)
		}
	}
}
