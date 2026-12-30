package main

import (
	"context"
	"net"
	"net/netip"
	"regexp"
	"sync"
	"time"
)

const (
	patience  = 4 * time.Second // for one connection or answer
	pingCount = 8
	pingGap   = 200 * time.Millisecond
)

// Servers run by Cloudflare, Google and Quad9, reached by number so that it
// works without DNS. One answer is enough.
var (
	knownServers  = []string{"1.1.1.1:443", "8.8.8.8:443", "9.9.9.9:443", "[2606:4700:4700::1111]:443"}
	publicServers = []string{"1.1.1.1:53", "8.8.8.8:53", "[2606:4700:4700::1111]:53"}
	knownNames    = []string{"example.com", "www.google.com", "www.wikipedia.org"}
)

// collect runs all the checks at the same time.
func collect(site *target) facts {
	var f facts
	f.online, f.iface = defaultRoute()
	if !f.online {
		f.selfAssigned = hasSelfAssigned()
		return f
	}
	f.vpn = vpnName.MatchString(f.iface)

	var wait sync.WaitGroup
	start := func(check func()) {
		wait.Add(1)
		go func() {
			defer wait.Done()
			check()
		}()
	}
	start(func() { f.wifi, f.signal = wifiSignal(f.iface) })
	start(func() {
		if f.router = findRouter(); f.router != "" {
			f.routerPing = pingMany(f.router)
			f.routerAnswers = len(f.routerPing.times) > 0 || opensAnyPort(f.router)
		}
	})
	start(func() { f.internet, f.internetTime = reachAny(knownServers, patience) })
	start(func() { f.internetPing = pingMany("1.1.1.1") })
	start(func() { f.dns = findsAny(askSystem) })
	start(func() { f.publicDNS = findsAny(askPublic) })
	start(func() { f.web = checkWeb(newClient(nil), portalChecks) })
	start(func() { f.secure = checkSecure(newClient(nil), secureChecks, patience) })

	client := newClient(nil)
	start(func() {
		proxy := systemProxy()
		if proxy != nil {
			f.proxy = proxy.Host
			through := newClient(proxy)
			f.proxyWorks = checkWeb(through, portalChecks).works || checkSecure(through, secureChecks, patience).works
			if f.proxyWorks {
				client = through
			}
		}
		if site != nil {
			f.site = checkSite(*site, client)
		}
	})
	wait.Wait()
	return f
}

// defaultRoute finds the connection used to reach the internet. Opening a UDP
// socket sends nothing, it only makes the system choose a route.
func defaultRoute() (bool, string) {
	for _, address := range []string{"1.1.1.1:53", "[2606:4700:4700::1111]:53"} {
		conn, err := net.Dial("udp", address)
		if err != nil {
			continue
		}
		local := conn.LocalAddr().(*net.UDPAddr).IP
		conn.Close()
		if local.IsLinkLocalUnicast() || local.IsLoopback() {
			continue
		}
		return true, interfaceWith(local)
	}
	return false, ""
}

func interfaceWith(ip net.IP) string {
	all, _ := net.Interfaces()
	for _, one := range all {
		addresses, _ := one.Addrs()
		for _, address := range addresses {
			if network, ok := address.(*net.IPNet); ok && network.IP.Equal(ip) {
				return one.Name
			}
		}
	}
	return ""
}

var (
	vpnName     = regexp.MustCompile(`(?i)^(tun|tap|wg|utun|ppp|ipsec|tailscale)\d*$|vpn|wireguard|tailscale|warp|proton|nordlynx|mullvad`)
	virtualName = regexp.MustCompile(`(?i)vethernet|virtualbox|vmware|vmnet|docker|^br-|^veth|^virbr|bluetooth`)
)

// hasSelfAssigned looks for a 169.254 address, which a computer gives itself
// when it is connected but no router gives it one.
func hasSelfAssigned() bool {
	all, _ := net.Interfaces()
	for _, one := range all {
		if one.Flags&net.FlagUp == 0 || virtualName.MatchString(one.Name) {
			continue
		}
		addresses, _ := one.Addrs()
		for _, address := range addresses {
			network, ok := address.(*net.IPNet)
			if ok && network.IP.To4() != nil && network.IP.IsLinkLocalUnicast() {
				return true
			}
		}
	}
	return false
}

// reachAny connects to all the addresses and reports the first success.
func reachAny(addresses []string, patience time.Duration) (bool, time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	begin := time.Now()
	results := make(chan bool, len(addresses))
	for _, address := range addresses {
		go func(address string) {
			conn, err := new(net.Dialer).DialContext(ctx, "tcp", address)
			if err == nil {
				conn.Close()
			}
			results <- err == nil
		}(address)
	}
	for range addresses {
		if <-results {
			return true, time.Since(begin)
		}
	}
	return false, 0
}

// opensAnyPort checks for a router that ignores pings. A refused connection
// is an answer too.
func opensAnyPort(host string) bool {
	results := make(chan bool, 3)
	for _, port := range []string{"53", "80", "443"} {
		go func(port string) {
			conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 2*time.Second)
			if err == nil {
				conn.Close()
			}
			results <- err == nil || isRefused(err)
		}(port)
	}
	return <-results || <-results || <-results
}

// ask finds the addresses of a name.
type ask func(ctx context.Context, name string) ([]netip.Addr, error)

// askSystem looks a name up like every other program on this computer. The dot
// at the end keeps the system from trying it inside the local network as well.
func askSystem(ctx context.Context, name string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", name+".")
}

// findsAny reports whether any of the well-known names is found.
func findsAny(find ask) bool {
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	results := make(chan bool, len(knownNames))
	for _, name := range knownNames {
		go func(name string) {
			addresses, _ := find(ctx, name)
			results <- hasRealAddress(addresses)
		}(name)
	}
	for range knownNames {
		if <-results {
			return true
		}
	}
	return false
}

func hasIPv4(addresses []netip.Addr) bool {
	for _, address := range addresses {
		if address.Unmap().Is4() {
			return true
		}
	}
	return false
}

func hasRealAddress(addresses []netip.Addr) bool {
	for _, address := range addresses {
		if a := address.Unmap(); !a.IsUnspecified() && !a.IsLoopback() {
			return true
		}
	}
	return false
}
