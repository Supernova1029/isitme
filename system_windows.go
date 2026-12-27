package main

import (
	"net/url"
	"time"
)

func findRouter() string {
	return parseWindowsRoutes(output(3*time.Second, "route", "print", "-4", "0.0.0.0"))
}

func wifiSignal(iface string) (bool, int) {
	return parseWindowsWifi(output(3*time.Second, "netsh", "wlan", "show", "interfaces"), iface)
}

func systemProxy() *url.URL {
	return parseWindowsProxy(output(3*time.Second, "reg", "query",
		`HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`))
}
