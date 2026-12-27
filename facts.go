package main

import (
	"net/netip"
	"sort"
	"time"
)

// facts is everything the checks found out. It holds no conclusions: those
// are made in diagnose.go, from these facts alone.
type facts struct {
	online       bool   // there is a route out of this computer
	selfAssigned bool   // a network is connected, but gave out no address
	iface        string // the network connection in use
	vpn          bool   // that connection is a VPN
	wifi         bool   // that connection is Wi-Fi
	signal       int    // Wi-Fi strength in percent, 0 if unknown

	router        string // address of the router, "" if unknown
	routerAnswers bool
	routerPing    pings

	internet     bool // a server was reached by its number, without DNS
	internetTime time.Duration
	internetPing pings

	dns       bool // names are found by the DNS server in use
	publicDNS bool // names are found by a public DNS server

	web    webFacts
	secure secureFacts

	proxy      string // proxy set on this computer, "" if none
	proxyWorks bool

	site *siteFacts // nil if no site was asked for
}

type webFacts struct {
	works    bool
	portal   bool          // something answered in place of the real site
	login    string        // where the portal sends people, if it said
	clockOff time.Duration // how far this computer's clock is ahead
}

type secureFacts struct {
	works   bool
	badCert bool // the connection was made, but the certificate was refused
}

// pings are the results of several pings to one address.
type pings struct {
	sent  int
	times []time.Duration // one for each answer
}

func (p pings) lost() int { return p.sent - len(p.times) }

// typical is the median time.
func (p pings) typical() time.Duration {
	if len(p.times) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), p.times...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[len(sorted)/2]
}

// unsteady reports whether a noticeable part of the pings got lost. If none
// were answered, pings are being ignored, which says nothing.
func (p pings) unsteady() bool {
	return len(p.times) > 0 && p.lost()*4 >= p.sent
}

// siteFacts is what was found out about the site that was asked for.
type siteFacts struct {
	target
	found       bool // the DNS server in use knows the name
	publicFound bool // a public DNS server knows it
	noSuchName  bool // the DNS servers answered that the name doesn't exist
	blockedName bool // the DNS server in use gave a dead address, a public one a real address
	onlyIPv6    bool // the name only has IPv6 addresses, and none that this computer can use
	refused     bool
	reset       bool
	cert        certProblem
	status      int // HTTP status, 0 if there was no answer
	time        time.Duration
}

// isLocal reports whether the site is on this computer or the home network.
func (s target) isLocal() bool {
	ip, err := netip.ParseAddr(s.host)
	return s.host == "localhost" || err == nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

type certProblem int

const (
	certFine certProblem = iota
	certExpired
	certWrongName
	certUntrusted
)
