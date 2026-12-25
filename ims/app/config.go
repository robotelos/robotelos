// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/ims/internal/isc"
)

// The settings of the Application Server.
const (
	envListen       = "ROBOTELOS_IMS_AS_LISTEN"
	envHost         = "ROBOTELOS_IMS_AS_HOST"
	envPeers        = "ROBOTELOS_IMS_AS_PEERS"
	envInsecureUDP  = "ROBOTELOS_IMS_AS_INSECURE_UDP"
	envHealthListen = "ROBOTELOS_IMS_AS_HEALTH_LISTEN"
	envDrain        = "ROBOTELOS_IMS_AS_DRAIN"
)

const (
	defaultHealthListen = "127.0.0.1:8091"
	defaultDrain        = 30 * time.Second
	maxDrain            = 10 * time.Minute
)

type config struct {
	sip          isc.Config
	healthListen string
	drain        time.Duration
}

// loadConfig reads the settings and reports every problem, not only the first. A problem names the setting and the
// rule, but not the value.
func loadConfig(getenv func(string) string) (config, []string) {
	var problems []string
	problem := func(name, format string, args ...any) {
		problems = append(problems, name+" "+fmt.Sprintf(format, args...))
	}
	get := func(name string) string { return strings.TrimSpace(getenv(name)) }
	cfg := config{healthListen: defaultHealthListen, drain: defaultDrain}

	listen, err := netip.ParseAddrPort(get(envListen))
	if err != nil || listen.Port() == 0 {
		problem(envListen, "must be an IP address and a port that is not 0, for example 192.0.2.50:5060")
	}
	cfg.sip.Listen = netip.AddrPortFrom(listen.Addr().Unmap(), listen.Port())

	cfg.sip.Host = get(envHost)
	if !validHost(cfg.sip.Host) {
		problem(envHost, "must be the host name or IP address under which the core calls this server, without a port")
	}

	if peers, fault := parsePeers(get(envPeers)); fault != "" {
		problem(envPeers, "%s", fault)
	} else {
		cfg.sip.Peers = peers
	}

	if confirmed, err := strconv.ParseBool(get(envInsecureUDP)); err != nil || !confirmed {
		problem(envInsecureUDP, "must be true: SIP over UDP proves no sender, so confirm that only the core can reach this network")
	}

	if v := get(envHealthListen); v != "" {
		_, port, err := net.SplitHostPort(v)
		number, portErr := strconv.ParseUint(port, 10, 16)
		if err != nil || portErr != nil || number == 0 {
			problem(envHealthListen, "must be an address and a port that is not 0, for example %s", defaultHealthListen)
		}
		cfg.healthListen = v
	}

	if v := get(envDrain); v != "" {
		cfg.drain, err = time.ParseDuration(v)
		if err != nil || cfg.drain < 0 || cfg.drain > maxDrain {
			problem(envDrain, "must be a duration from 0s to 10m, for example 30s")
		}
	}
	return cfg, problems
}

// parsePeers reads name=ip:port, separated by commas. A fault tells the number of the entry.
func parsePeers(value string) (peers []isc.Peer, fault string) {
	if value == "" {
		return nil, "must name at least one core server as name=ip:port"
	}
	seen := map[netip.Addr]bool{}
	for i, entry := range strings.Split(value, ",") {
		name, address, _ := strings.Cut(entry, "=")
		name = strings.TrimSpace(name)
		addr, err := netip.ParseAddrPort(strings.TrimSpace(address))
		if err != nil || addr.Port() == 0 || addr.Addr().IsUnspecified() || !validHost(name) {
			return nil, fmt.Sprintf("entry %d must be name=ip:port with a host name, an IP address and a port that is not 0", i+1)
		}
		ip := addr.Addr().Unmap()
		if seen[ip] {
			return nil, fmt.Sprintf("entry %d repeats an IP address", i+1)
		}
		seen[ip] = true
		peers = append(peers, isc.Peer{Name: name, Addr: netip.AddrPortFrom(ip, addr.Port())})
	}
	return peers, ""
}

// hostName is the grammar of RFC 3261 section 25.1: the last label starts with a letter, so a mistyped IP address is
// no host name.
var hostName = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?\.)*[A-Za-z](?:[A-Za-z0-9-]*[A-Za-z0-9])?$`)

func validHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" && !ip.IsUnspecified()
	}
	return len(host) <= 253 && hostName.MatchString(host)
}
