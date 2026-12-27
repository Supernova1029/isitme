//go:build !windows && !darwin

package main

import (
	"net/url"
	"os"
)

func findRouter() string {
	text, _ := os.ReadFile("/proc/net/route")
	return parseLinuxRoutes(string(text))
}

func wifiSignal(iface string) (bool, int) {
	text, _ := os.ReadFile("/proc/net/wireless")
	return parseLinuxWifi(string(text), iface)
}

func systemProxy() *url.URL { return proxyFromEnvironment() }
