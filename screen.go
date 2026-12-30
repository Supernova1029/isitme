package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// step is one line of the list of checks.
type step struct {
	level  level
	name   string
	detail string
}

// steps lists the checks, from this computer outwards.
func steps(f facts) []step {
	if !f.online {
		detail := "not connected to a network"
		if f.selfAssigned {
			detail = "connected, but without an address"
		}
		return []step{{bad, "Network", detail}}
	}

	network := step{good, "Network", f.iface}
	if f.wifi && f.signal > 0 {
		network.detail += fmt.Sprintf(", signal %d%%", f.signal)
		if f.signal < weakSignal {
			network.level = warn
		}
	}

	router := step{unknown, "Router", "couldn't find its address"}
	if f.router != "" {
		router.detail = f.router + " doesn't answer"
		if f.routerAnswers {
			router.level, router.detail = good, f.router+" answers"
			describePings(&router, f.routerPing, routerStruggles(f))
		} else if f.internet {
			router.detail = f.router + " ignores pings, which is fine"
		} else {
			router.level = bad
		}
	}

	internet := step{bad, "Internet", "can't be reached"}
	if f.internet {
		internet.level, internet.detail = good, "reached in "+milliseconds(f.internetTime)
		if len(f.internetPing.times) > 0 {
			internet.detail = "answers"
			describePings(&internet, f.internetPing, struggles(f.internetPing, slowInternet))
		}
	}

	names := step{bad, "DNS", "names can't be found"}
	if f.dns {
		names.level, names.detail = good, "names are found"
	} else if f.publicDNS {
		names.detail = "your server doesn't find names, a public one does"
	}

	web := step{bad, "Websites", "don't open"}
	switch {
	case f.proxy != "" && f.proxyWorks:
		web.level, web.detail = good, "open, through the proxy "+f.proxy
	case f.proxy != "":
		web.detail = "the proxy " + f.proxy + " doesn't work"
	case f.secure.works:
		web.level, web.detail = good, "open"
	case f.web.portal && !f.web.works:
		web.detail = "a login page answers instead"
	case f.secure.badCert:
		web.detail = "secure sites can't prove who they are"
	}
	list := []step{network, router, internet, names, web}
	if f.proxyWorks {
		// Some offices only let the proxy out, so the rest needn't work.
		for i := range list {
			if list[i].level == bad {
				list[i].level = unknown
			}
		}
	}

	if f.site != nil {
		site := step{bad, f.site.host, "doesn't answer"}
		switch {
		case f.site.status >= 400:
			site.detail = fmt.Sprintf("answers with error %d", f.site.status)
			if diagnoseSite(*f.site, "").level == good {
				site.level = good
			}
		case f.site.status > 0:
			site.level, site.detail = good, "opens in "+milliseconds(f.site.time)
		case f.site.onlyIPv6:
			site.detail = "only works over IPv6"
		case !f.site.found:
			site.detail = "name not found"
		case f.site.blockedName:
			site.detail = "blocked"
		case f.site.cert != certFine:
			site.detail = "has a bad certificate"
		case f.site.refused:
			site.detail = "refuses connections"
		case f.site.reset:
			site.detail = "cuts the connection"
		}
		list = append(list, site)
	}
	return list
}

func describePings(s *step, p pings, struggling bool) {
	if len(p.times) == 0 {
		return
	}
	s.detail += " in " + milliseconds(p.typical())
	if struggling {
		s.level = warn
		if p.lost() > 0 {
			s.detail += fmt.Sprintf(", %d of %d messages lost", p.lost(), p.sent)
		}
	}
}

func milliseconds(d time.Duration) string {
	if d < time.Millisecond {
		return "under 1 ms"
	}
	if d >= 10*time.Second {
		return fmt.Sprintf("%.0f s", d.Seconds())
	}
	if d >= time.Second {
		return fmt.Sprintf("%.1f s", d.Seconds())
	}
	return fmt.Sprintf("%d ms", d.Milliseconds())
}

// screen prints to the terminal, or plainly to a file or another program.
type screen struct {
	out      *os.File
	terminal bool
	colour   bool
}

func newScreen(out *os.File) *screen {
	terminal := enableColour(out)
	return &screen{out: out, terminal: terminal, colour: terminal && os.Getenv("NO_COLOR") == ""}
}

func (s *screen) waiting(text string) {
	if s.terminal {
		fmt.Fprint(s.out, "\n  ", text)
	}
}

// line prints a line in place of the status.
func (s *screen) line(text string) {
	if s.terminal {
		fmt.Fprint(s.out, "\r\x1b[2K")
	}
	fmt.Fprintln(s.out, text)
}

// status shows a text that the next line or status replaces.
func (s *screen) status(text string) {
	if s.terminal {
		fmt.Fprint(s.out, "\r\x1b[2K  ", s.paint("2", text))
	}
}

func (s *screen) paint(code, text string) string {
	if !s.colour {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (s *screen) show(list []step, d diagnosis) {
	if s.terminal {
		fmt.Fprint(s.out, "\r\x1b[2K")
	} else {
		fmt.Fprintln(s.out)
	}

	width := 0
	for _, one := range list {
		width = max(width, len([]rune(one.name)))
	}
	for _, one := range list {
		mark := map[level]string{
			good:    s.paint("32", "ok  "),
			warn:    s.paint("33", "weak"),
			bad:     s.paint("31", "FAIL"),
			unknown: s.paint("2", "?   "),
		}[one.level]
		fmt.Fprintf(s.out, "  %s  %-*s  %s\n", mark, width, one.name, one.detail)
	}

	headline := map[level]string{good: "1;32", warn: "1;33", bad: "1;31"}[d.level]
	fmt.Fprintf(s.out, "\n  %s\n", s.paint(headline, d.headline))
	if d.why != "" {
		fmt.Fprintln(s.out, wrap(d.why, "  ", "  "))
	}
	if len(d.fixes) > 0 {
		fmt.Fprintln(s.out, "\n  What to do:")
		for i, fix := range d.fixes {
			fmt.Fprintln(s.out, wrap(fix, fmt.Sprintf("  %d. ", i+1), "     "))
		}
	}
	fmt.Fprintln(s.out)
}

// wrap breaks text into lines of at most 78 characters.
func wrap(text, first, rest string) string {
	var lines []string
	line, empty := first, true
	for _, word := range strings.Fields(text) {
		if !empty && len([]rune(line))+1+len([]rune(word)) > 78 {
			lines = append(lines, line)
			line, empty = rest, true
		}
		if !empty {
			line += " "
		}
		line += word
		empty = false
	}
	return strings.Join(append(lines, line), "\n")
}
