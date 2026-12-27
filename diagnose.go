package main

import (
	"fmt"
	"time"
)

// level says how bad something is.
type level int

const (
	good level = iota
	warn
	bad
	unknown
)

// diagnosis is the answer: what is wrong, and what to do about it.
type diagnosis struct {
	level    level
	headline string
	why      string
	fixes    []string
}

const (
	slowRouter   = 100 * time.Millisecond
	slowInternet = 400 * time.Millisecond
	weakSignal   = 40 // percent
	wrongClock   = 5 * time.Minute
)

// diagnose finds the first thing that is broken, going from this computer
// outwards, because everything after it fails too.
func diagnose(f facts, system string) diagnosis {
	if problem, broken := connectionProblem(f, system); broken {
		return problem
	}
	if f.site != nil {
		return diagnoseSite(*f.site, system)
	}
	if weak, found := weakness(f); found {
		return weak
	}
	return diagnosis{level: good, headline: "Your internet is working.",
		why: "If one site doesn't open, check it by name, like this: isitme github.com"}
}

func connectionProblem(f facts, system string) (diagnosis, bool) {
	viaProxy := f.proxy != "" && f.proxyWorks
	switch {
	case !f.online && f.selfAssigned:
		return diagnosis{bad, "It's your network: the router didn't give this computer an address.",
			"The cable or Wi-Fi is connected, but the router isn't handing out addresses, so nothing can be sent.",
			[]string{
				"Turn Wi-Fi off and on again, or unplug the cable and plug it back in.",
				"Restart the router: unplug it for 30 seconds, then wait 2 minutes.",
				"If other devices work, forget the Wi-Fi network on this computer and join it again.",
			}}, true
	case !f.online:
		return diagnosis{bad, "It's you: this computer isn't connected to a network.",
			"There is no Wi-Fi or cable connection that leads to the internet.",
			[]string{
				"Check that Wi-Fi is on and airplane mode is off, then pick your network.",
				"With a cable, check that both ends click in.",
			}}, true

	case f.secure.works && f.proxy != "" && !f.proxyWorks:
		return diagnosis{bad, "It's you: this computer is set to use a proxy that doesn't work.",
			"The internet itself works. But browsers go through the proxy at " + f.proxy + ", which isn't passing anything on. A VPN or another program may have left this setting behind.",
			[]string{proxyFix(system)}}, true
	case f.web.works && f.secure.works, viaProxy:
		return diagnosis{}, false

	case f.web.portal && !f.web.works && !f.secure.works:
		fix := "Open http://neverssl.com in your browser. The login page should appear in its place."
		if f.web.login != "" {
			fix = "Open " + f.web.login + " in your browser, or http://neverssl.com if that doesn't work."
		}
		return diagnosis{bad, "It's the network: it wants you to log in first.",
			"Something on this network answers in place of the real websites. Hotels, cafés and campuses do this until you log in or accept their terms. Some providers do it when a bill or data plan has run out.",
			[]string{fix, "If you use a VPN, turn it off until you have logged in."}}, true

	case !f.internet && !f.web.works && !f.secure.works && f.vpn:
		return diagnosis{bad, "It's probably your VPN: nothing gets through it.",
			"This computer sends everything through the VPN connection \"" + f.iface + "\", and no answers come back.",
			[]string{"Turn the VPN off and run isitme again.", "If that helps, connect the VPN to another server, or update it."}}, true
	case !f.internet && !f.web.works && !f.secure.works && !f.dns && f.router != "" && !f.routerAnswers:
		fixes := []string{"Restart the router: unplug it for 30 seconds, then wait 2 minutes."}
		if f.wifi {
			fixes = append([]string{"Move closer to the router, or turn Wi-Fi off and on again."}, fixes...)
		} else {
			fixes = append([]string{"Unplug the network cable and plug it back in, or try another one."}, fixes...)
		}
		return diagnosis{bad, "It's your network: the router isn't answering.",
			"This computer is connected, but the router at " + f.router + " doesn't reply and neither does anything beyond it.",
			fixes}, true
	case !f.internet && !f.web.works && !f.secure.works:
		why := "No server on the internet could be reached."
		if f.routerAnswers {
			why = "Your computer and router are fine. The break is between the router and the internet."
		}
		return diagnosis{bad, "It's probably your internet provider, not you.", why,
			[]string{
				"Restart the modem and router: unplug them for 30 seconds, then wait 2 minutes.",
				"Look at the modem. A red or blinking internet light means the line is down.",
				"Use mobile data to see if your provider reports an outage, or call them.",
			}}, true

	case !f.dns && f.publicDNS:
		return diagnosis{bad, "It's the DNS server: names like google.com can't be found.",
			"The internet works, but the server that turns names into addresses doesn't. Usually the router or the provider runs it. A public one does answer.",
			[]string{"Restart the router.", dnsFix(system)}}, true
	case !f.dns:
		return diagnosis{bad, "It's DNS: names like google.com can't be found.",
			"Servers can be reached by number, but no DNS server answers, not even public ones. A firewall, a VPN or the network itself may be blocking them.",
			[]string{
				"Turn off any VPN, firewall or ad blocker for a moment and try again.",
				"Restart the router.",
				"On a work or school network, ask the people who run it.",
			}}, true

	case !f.secure.works && clockWrong(f):
		return diagnosis{bad, "It's you: this computer's clock is wrong.",
			"It is " + about(f.web.clockOff) + ". Secure sites check the time, so they refuse to open.",
			[]string{"Turn on setting the time automatically in the date and time settings."}}, true
	case !f.secure.works && f.secure.badCert:
		return diagnosis{bad, "Something is intercepting secure connections.",
			"Secure sites answer with a certificate this computer doesn't trust. It can be an antivirus program or a work or school network that inspects traffic, but also someone listening in.",
			[]string{
				"Don't type passwords or ignore browser warnings on this network.",
				"Try another network, such as mobile data. If it works there, the network is the cause.",
				"If it happens everywhere, look for an antivirus program that scans web traffic.",
			}}, true
	case !f.web.works && !f.secure.works, !f.secure.works:
		return diagnosis{bad, "Something is blocking websites.",
			"The internet can be reached and names are found, but secure websites don't open. A firewall, antivirus program or VPN is the usual cause.",
			[]string{"Turn off any VPN, firewall or antivirus web protection for a moment and try again.", "Restart the router."}}, true
	}
	// Only plain http is blocked. Almost everything uses https.
	return diagnosis{}, false
}

// weakness looks for a connection that works, but badly.
func weakness(f facts) (diagnosis, bool) {
	weak := f.wifi && f.signal > 0 && f.signal < weakSignal
	badRouter := routerStruggles(f)
	closer := []string{
		"Move closer to the router, or move the router into the open.",
		"Use the 5 GHz network when near the router, and 2.4 GHz when far away.",
		"Pause big downloads, and restart the router if it stays like this.",
	}
	switch {
	case badRouter && f.wifi:
		return diagnosis{warn, "The internet works, but your Wi-Fi is unreliable.",
			"Messages between this computer and the router are slow or get lost, so everything after it is too.", closer}, true
	case badRouter:
		return diagnosis{warn, "The internet works, but your own network is unreliable.",
			"Messages between this computer and the router are slow or get lost.",
			[]string{"Try another cable or another port on the router.", "Restart the router."}}, true
	case weak:
		return diagnosis{warn, "The internet works, but your Wi-Fi signal is weak.",
			fmt.Sprintf("The signal is %d%%. Below %d%%, video calls and downloads often stutter.", f.signal, weakSignal), closer}, true
	case struggles(f.internetPing, slowInternet):
		why := "Messages to the internet are slow or get lost."
		if len(f.routerPing.times) > 0 {
			why = "The connection to your router is fine, but messages beyond it are slow or get lost."
		}
		return diagnosis{warn, "The internet works, but it is unreliable.", why,
			[]string{
				"Check if someone is downloading or streaming something big.",
				"Run isitme again in a few minutes. If it stays like this, tell your provider.",
			}}, true
	case clockWrong(f):
		return diagnosis{warn, "The internet works, but this computer's clock is wrong.",
			"It is " + about(f.web.clockOff) + ". That can stop some sites and apps from working.",
			[]string{"Turn on setting the time automatically in the date and time settings."}}, true
	}
	return diagnosis{}, false
}

func diagnoseSite(s siteFacts, system string) diagnosis {
	tellThem := []string{"Wait a while and try again. There is nothing to fix on your side."}
	browser := []string{
		"Reload the page with Ctrl+F5.",
		"Try a private window. If that works, clear the site's cookies or turn off extensions.",
	}
	if system == "darwin" {
		browser[0] = "Reload the page with Cmd+Shift+R."
	}
	elsewhere := []string{
		"Try it on your phone with Wi-Fi off. If it opens there, your network or provider is blocking it.",
		"If it doesn't open there either, the site is down. Try again later.",
	}
	switch {
	case s.status >= 500:
		return diagnosis{bad, "It's not you: " + s.host + " is having problems.",
			fmt.Sprintf("Your internet works and the site answers, but with an error of its own (%d).", s.status), tellThem}
	case s.status == 404 || s.status == 410:
		return diagnosis{bad, s.host + " is up, but that page doesn't exist.",
			fmt.Sprintf("The site answered with \"not found\" (%d).", s.status), []string{"Check the address for typing mistakes."}}
	case s.status == 401 || s.status == 403 || s.status == 429 || s.status == 451:
		return diagnosis{good, s.host + " is up.",
			fmt.Sprintf("It didn't let isitme in (%d), but many sites only let in browsers. If your browser is refused too, the site is blocking you or your network.", s.status), nil}
	case s.status > 0:
		return diagnosis{level: good, headline: s.host + " is up, and it opens from here.",
			why: "If it doesn't open in your browser, the browser is the problem.", fixes: browser}

	case s.blockedName:
		return diagnosis{bad, s.host + " is blocked by your network or this computer.",
			"Your DNS server gives a dead address for it, while a public one gives a real address. Ad blockers, parental controls and the hosts file do this.",
			[]string{"If you run an ad blocker or parental controls, look for this site in its list.", "On a work or school network, ask the people who run it."}}
	case !s.found && s.noSuchName:
		return diagnosis{bad, "There is no site called " + s.host + ".",
			"DNS servers say that the name doesn't exist.", []string{"Check the name for typing mistakes."}}
	case s.onlyIPv6:
		return diagnosis{bad, s.host + " only works over IPv6, and your connection doesn't have that.",
			"IPv6 is the newer kind of internet address. Almost every other site works without it.",
			[]string{"Ask your provider if they offer IPv6, or try mobile data, which often has it."}}
	case !s.found && s.publicFound:
		return diagnosis{bad, "It's your DNS server: it can't find " + s.host + ".",
			"A public DNS server does find it. The site may be new, or your provider's server may be out of date or blocking it.",
			[]string{"Restart the router.", dnsFix(system)}}
	case !s.found:
		return diagnosis{bad, "It's not you: the address of " + s.host + " can't be looked up.",
			"Other sites work. The DNS servers of this site seem to be broken.", tellThem}

	case s.cert == certExpired:
		return diagnosis{bad, "It's not you: " + s.host + " has an expired certificate.",
			"The owner has to renew it. Until then, browsers show a warning.", []string{"Don't type passwords there until it is fixed."}}
	case s.cert == certWrongName || s.cert == certUntrusted:
		return diagnosis{bad, s.host + " can't prove who it is.",
			"Its certificate is for another site or isn't trusted. The site may be set up wrongly, or something is answering in its place.",
			[]string{"Don't type passwords there.", "Check the name for typing mistakes."}}
	case s.isLocal() && s.refused:
		return diagnosis{bad, "Nothing is running at " + s.url + ".",
			"The computer answers, but no program is listening there.",
			[]string{"Start the program, and check that it uses this port."}}
	case s.isLocal():
		return diagnosis{bad, s.host + ", on your own network, isn't answering.",
			"Your internet works, but this device doesn't reply.",
			[]string{"Check that the device is on and connected to the same network.", "Check its address. Routers sometimes give devices a new one."}}
	case s.refused:
		return diagnosis{bad, "It's not you: " + s.host + " is refusing connections.",
			"The computer behind it is on, but the website on it isn't running.", tellThem}
	case s.reset:
		return diagnosis{bad, "The connection to " + s.host + " gets cut off.",
			"Other sites work. Either the site is broken, or something on the way is blocking it.", elsewhere}
	}
	return diagnosis{bad, s.host + " isn't answering.",
		"Other sites work, so your internet is fine. Either the site is down, or something on the way is blocking it.", elsewhere}
}

func struggles(p pings, slow time.Duration) bool { return p.unsteady() || p.typical() > slow }

// routerStruggles reports whether the way to the router is slow or loses
// messages. Many routers answer only some pings, to save themselves work. So
// if pings to the internet, which pass through the router, do well, then the
// router is fine whatever its own answers look like.
func routerStruggles(f facts) bool {
	beyondIsFine := len(f.internetPing.times) > 0 && !struggles(f.internetPing, slowInternet)
	return struggles(f.routerPing, slowRouter) && !beyondIsFine
}

func clockWrong(f facts) bool { return f.web.clockOff.Abs() > wrongClock }

func about(off time.Duration) string {
	direction := "ahead"
	if off < 0 {
		direction = "behind"
	}
	off = off.Abs()
	switch {
	case off >= 48*time.Hour:
		return fmt.Sprintf("about %d days %s", int(off.Hours()/24+0.5), direction)
	case off >= 2*time.Hour:
		return fmt.Sprintf("about %d hours %s", int(off.Hours()+0.5), direction)
	}
	return fmt.Sprintf("about %d minutes %s", int(off.Minutes()+0.5), direction)
}

func proxyFix(system string) string {
	switch system {
	case "windows":
		return "Open Settings > Network & internet > Proxy, and turn off \"Use a proxy server\"."
	case "darwin":
		return "Open System Settings > Network, pick your connection, then Details > Proxies, and turn them off."
	}
	return "Turn the proxy off in the network settings, and check the HTTPS_PROXY and HTTP_PROXY variables."
}

func dnsFix(system string) string {
	const servers = "Or use another DNS server, such as 1.1.1.1 or 8.8.8.8. "
	switch system {
	case "windows":
		return servers + "It's in Settings > Network & internet, under your connection, at DNS server assignment."
	case "darwin":
		return servers + "It's in System Settings > Network, under your connection, at Details > DNS."
	}
	return servers + "It's in the network settings, under your connection, at IPv4."
}
