package main

import (
	"net/url"
	"time"
)

func findRouter() string {
	return parseMacRoute(output(3*time.Second, "route", "-n", "get", "default"))
}

func wifiSignal(iface string) (bool, int) {
	return parseMacWifi(output(6*time.Second, "system_profiler", "SPAirPortDataType"), iface)
}

func systemProxy() *url.URL {
	return parseMacProxy(output(3*time.Second, "scutil", "--proxy"))
}
