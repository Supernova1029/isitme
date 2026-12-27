package main

import (
	"strings"
	"testing"
	"time"
)

func times(sent int, each ...int) pings {
	p := pings{sent: sent}
	for _, ms := range each {
		p.times = append(p.times, time.Duration(ms)*time.Millisecond)
	}
	return p
}

// working is a connection with nothing wrong. Tests break parts of it.
func working() facts {
	return facts{
		online: true, iface: "Wi-Fi", wifi: true, signal: 80,
		router: "192.168.1.1", routerAnswers: true, routerPing: times(4, 2, 2, 3, 2),
		internet: true, internetTime: 20 * time.Millisecond, internetPing: times(4, 20, 21, 20, 22),
		dns: true, publicDNS: true,
		web: webFacts{works: true}, secure: secureFacts{works: true},
	}
}

// cutOff makes everything beyond the router fail.
func cutOff(f *facts) {
	f.internet, f.dns, f.publicDNS = false, false, false
	f.internetPing = pings{sent: 4}
	f.web, f.secure = webFacts{}, secureFacts{}
}

func TestDiagnose(t *testing.T) {
	cases := []struct {
		name  string
		spoil func(f *facts)
		level level
		want  string // part of the headline
	}{
		{"all fine", func(f *facts) {}, good, "is working"},
		{"not connected", func(f *facts) { *f = facts{} }, bad, "isn't connected"},
		{"no address", func(f *facts) { *f = facts{selfAssigned: true} }, bad, "didn't give this computer an address"},
		{"provider down", cutOff, bad, "internet provider"},
		{"provider down, router ignores pings", func(f *facts) { cutOff(f); f.routerPing = pings{sent: 4} }, bad, "internet provider"},
		{"router dead", func(f *facts) { cutOff(f); f.routerAnswers = false; f.routerPing = pings{sent: 4} }, bad, "router isn't answering"},
		{"vpn dead", func(f *facts) { cutOff(f); f.vpn = true; f.router = "" }, bad, "VPN"},
		{"login page", func(f *facts) { cutOff(f); f.dns = true; f.web = webFacts{portal: true} }, bad, "log in"},
		{"login page catches everything", func(f *facts) { f.secure = secureFacts{badCert: true}; f.web = webFacts{portal: true} }, bad, "log in"},
		{"dns server down", func(f *facts) { f.dns = false; f.web = webFacts{}; f.secure = secureFacts{} }, bad, "It's the DNS server"},
		{"all dns blocked", func(f *facts) { f.dns, f.publicDNS = false, false; f.web = webFacts{}; f.secure = secureFacts{} }, bad, "It's DNS"},
		{"public dns blocked only", func(f *facts) { f.publicDNS = false }, good, "is working"},
		{"clock breaks sites", func(f *facts) { f.secure = secureFacts{badCert: true}; f.web.clockOff = -400 * 24 * time.Hour }, bad, "clock is wrong"},
		{"clock is off", func(f *facts) { f.web.clockOff = 20 * time.Minute }, warn, "clock is wrong"},
		{"intercepted", func(f *facts) { f.secure = secureFacts{badCert: true} }, bad, "intercepting"},
		{"firewall", func(f *facts) { f.secure = secureFacts{} }, bad, "blocking websites"},
		{"dead proxy", func(f *facts) { f.proxy = "127.0.0.1:8080" }, bad, "proxy that doesn't work"},
		{"only the proxy gets out", func(f *facts) { cutOff(f); f.proxy, f.proxyWorks = "proxy.office:80", true }, good, "is working"},
		{"weak signal", func(f *facts) { f.signal = 25 }, warn, "signal is weak"},
		{"bad Wi-Fi", func(f *facts) { f.routerPing = times(8, 3, 200); f.internetPing = times(8, 30, 300) }, warn, "Wi-Fi is unreliable"},
		{"bad cable", func(f *facts) { f.wifi = false; f.routerPing = times(8, 3); f.internetPing = times(8, 30) }, warn, "own network is unreliable"},
		{"bad line", func(f *facts) { f.internetPing = times(8, 30, 40, 50) }, warn, "it is unreliable"},
		{"router limits pings", func(f *facts) { f.routerPing = times(8, 2) }, good, "is working"},
		{"network ignores pings", func(f *facts) { f.routerPing = pings{sent: 8}; f.internetPing = pings{sent: 8} }, good, "is working"},
		{"one lost ping", func(f *facts) { f.internetPing = times(8, 9, 9, 9, 9, 9, 9, 9) }, good, "is working"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := working()
			c.spoil(&f)
			got := diagnose(f, "windows")
			if got.level != c.level || !strings.Contains(got.headline, c.want) {
				t.Errorf("got level %d, %q; want level %d, %q", got.level, got.headline, c.level, c.want)
			}
		})
	}
}

func TestDiagnoseSite(t *testing.T) {
	cases := []struct {
		name  string
		site  siteFacts
		level level
		want  string
	}{
		{"up", siteFacts{found: true, status: 200}, good, "opens from here"},
		{"error", siteFacts{found: true, status: 503}, bad, "having problems"},
		{"no page", siteFacts{found: true, status: 404}, bad, "page doesn't exist"},
		{"browsers only", siteFacts{found: true, status: 403}, good, "is up"},
		{"no name", siteFacts{noSuchName: true}, bad, "no site called"},
		{"only public dns", siteFacts{publicFound: true}, bad, "your DNS server"},
		{"only IPv6", siteFacts{publicFound: true, onlyIPv6: true}, bad, "only works over IPv6"},
		{"dns broken", siteFacts{}, bad, "can't be looked up"},
		{"blocked name", siteFacts{found: true, blockedName: true, refused: true}, bad, "is blocked"},
		{"expired", siteFacts{found: true, cert: certExpired}, bad, "expired"},
		{"wrong name", siteFacts{found: true, cert: certWrongName}, bad, "prove who it is"},
		{"refused", siteFacts{found: true, refused: true}, bad, "refusing"},
		{"reset", siteFacts{found: true, reset: true}, bad, "cut off"},
		{"silent", siteFacts{found: true}, bad, "isn't answering"},
		{"local refused", siteFacts{target: target{"localhost", "http://localhost:3000"}, found: true, refused: true}, bad, "Nothing is running at http://localhost:3000"},
		{"local silent", siteFacts{target: target{"192.168.1.50", "https://192.168.1.50"}, found: true}, bad, "own network"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.site.host == "" {
				c.site.target = target{"example.com", "https://example.com"}
			}
			f := working()
			f.site = &c.site
			got := diagnose(f, "linux")
			if got.level != c.level || !strings.Contains(got.headline, c.want) {
				t.Errorf("got level %d, %q; want level %d, %q", got.level, got.headline, c.level, c.want)
			}
			cutOff(&f)
			if got := diagnose(f, "linux"); !strings.Contains(got.headline, "provider") {
				t.Errorf("without internet, got %q", got.headline)
			}
		})
	}
}

// The list of checks and the answer must never contradict each other, in any
// combination of facts.
func TestStepsAgreeWithDiagnosis(t *testing.T) {
	const switches = 13
	for bits := 0; bits < 1<<switches; bits++ {
		on := func(i int) bool { return bits&(1<<i) != 0 }
		f := facts{
			online: true, iface: "eth0", signal: 80,
			vpn: on(0), wifi: on(1), routerAnswers: on(2), internet: on(3), dns: on(4), publicDNS: on(5),
			web:    webFacts{works: on(6), portal: on(7)},
			secure: secureFacts{works: on(8), badCert: on(9)},
		}
		if on(10) {
			f.router = "10.0.0.1"
		}
		if on(11) {
			f.proxy, f.proxyWorks = "proxy:80", on(12)
		}
		// Without a working connection, sites can't have opened.
		if (f.web.works || f.secure.works) && !(f.internet && f.dns) {
			continue
		}
		answer := diagnose(f, "linux")
		failed := false
		for _, one := range steps(f) {
			failed = failed || one.level == bad
		}
		if (answer.level == bad) != failed {
			t.Fatalf("%+v\nfailed step: %v, but the answer is %q", f, failed, answer.headline)
		}
		if answer.level == bad && len(answer.fixes) == 0 {
			t.Fatalf("no advice for %q", answer.headline)
		}
	}
}

func TestAbout(t *testing.T) {
	for off, want := range map[time.Duration]string{
		10 * time.Minute:      "about 10 minutes ahead",
		-3 * time.Hour:        "about 3 hours behind",
		-400 * 24 * time.Hour: "about 400 days behind",
	} {
		if got := about(off); got != want {
			t.Errorf("about(%v) = %q, want %q", off, got, want)
		}
	}
}

func TestWrap(t *testing.T) {
	got := wrap(strings.Repeat("word ", 40), "  1. ", "     ")
	for i, line := range strings.Split(got, "\n") {
		if len(line) > 78 || strings.HasSuffix(line, " ") {
			t.Errorf("bad line %q", line)
		}
		if i > 0 && !strings.HasPrefix(line, "     word") {
			t.Errorf("line isn't indented: %q", line)
		}
	}
}
