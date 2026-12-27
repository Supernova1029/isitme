package main

import (
	"testing"
	"time"
)

func TestParsePing(t *testing.T) {
	cases := []struct {
		name, text string
		time       time.Duration
		ok         bool
	}{
		{"windows", "Reply from 1.1.1.1: bytes=32 time=20ms TTL=56", 20 * time.Millisecond, true},
		{"windows, fast", "Reply from 192.168.1.1: bytes=32 time<1ms TTL=64", time.Millisecond, true},
		{"windows, german", "Antwort von 1.1.1.1: Bytes=32 Zeit=14ms TTL=57", 14 * time.Millisecond, true},
		{"windows, french", "Réponse de 1.1.1.1 : octets=32 temps=9 ms TTL=57", 9 * time.Millisecond, true},
		{"linux", "64 bytes from 1.1.1.1: icmp_seq=1 ttl=57 time=12.5 ms", 12500 * time.Microsecond, true},
		{"unreachable", "Reply from 192.168.1.23: Destination host unreachable.", 0, false},
		{"timeout", "Request timed out.", 0, false},
		{"nothing", "", 0, false},
	}
	for _, c := range cases {
		if took, ok := parsePing(c.text); took != c.time || ok != c.ok {
			t.Errorf("%s: got %v, %v", c.name, took, ok)
		}
	}
}

func TestParseWindowsRoutes(t *testing.T) {
	text := "IPv4 Route Table\r\nActive Routes:\r\n" +
		"Network Destination        Netmask          Gateway       Interface  Metric\r\n" +
		"          0.0.0.0          0.0.0.0         10.0.0.1        10.0.0.7    281\r\n" +
		"          0.0.0.0          0.0.0.0      192.168.1.1     192.168.1.23     35\r\n" +
		"Persistent Routes:\r\n  None\r\n"
	if got := parseWindowsRoutes(text); got != "192.168.1.1" {
		t.Errorf("got %q", got)
	}
	vpn := "          0.0.0.0          0.0.0.0         On-link         10.8.0.2      5\r\n"
	if got := parseWindowsRoutes(vpn); got != "" {
		t.Errorf("a VPN has no router, got %q", got)
	}
}

func TestParseLinuxRoutes(t *testing.T) {
	text := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"wlan0\t00000000\t0101A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n" +
		"eth0\t00000000\t0100000A\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"eth0\t0000000A\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n"
	if got := parseLinuxRoutes(text); got != "10.0.0.1" {
		t.Errorf("got %q", got)
	}
}

func TestParseMacRoute(t *testing.T) {
	if got := parseMacRoute("   route to: default\ndestination: default\n    gateway: 192.168.0.1\n  interface: en0\n"); got != "192.168.0.1" {
		t.Errorf("got %q", got)
	}
	if got := parseMacRoute("    gateway: index: 17 utun4\n"); got != "" {
		t.Errorf("a VPN has no router, got %q", got)
	}
}

func TestParseWifi(t *testing.T) {
	windows := "\r\nThere is 1 interface on the system: \r\n\r\n    Name                   : Wi-Fi\r\n    State                  : connected\r\n    Signal                 : 81% \r\n    Rssi                   : -59\r\n\r\n"
	linux := "Inter-| sta-|   Quality        |\n face | tus | link level noise |\n wlan0: 0000   54.  -56.  -256        0      0\n"
	mac := "Wi-Fi:\n\n      Interfaces:\n        en0:\n          Status: Connected\n          Current Network Information:\n            Home:\n              Signal / Noise: -60 dBm / -90 dBm\n          Other Local Wi-Fi Networks:\n            Other:\n              Signal / Noise: -85 dBm / -90 dBm\n        awdl0:\n"
	cases := []struct {
		name        string
		parse       func(string, string) (bool, int)
		text, iface string
		wifi        bool
		signal      int
	}{
		{"windows", parseWindowsWifi, windows, "Wi-Fi", true, 81},
		{"windows cable", parseWindowsWifi, windows, "Ethernet", false, 0},
		{"linux", parseLinuxWifi, linux, "wlan0", true, 88},
		{"linux cable", parseLinuxWifi, linux, "eth0", false, 0},
		{"mac", parseMacWifi, mac, "en0", true, 80},
		{"mac cable", parseMacWifi, mac, "en5", false, 0},
		{"mac, not on wifi", parseMacWifi, mac, "awdl0", true, 0},
	}
	for _, c := range cases {
		if wifi, signal := c.parse(c.text, c.iface); wifi != c.wifi || signal != c.signal {
			t.Errorf("%s: got %v, %d", c.name, wifi, signal)
		}
	}
}

func TestParseProxy(t *testing.T) {
	windows := func(enable, server string) string {
		return "\r\nHKEY_CURRENT_USER\\Software\r\n    ProxyEnable    REG_DWORD    " + enable + "\r\n    ProxyServer    REG_SZ    " + server + "\r\n"
	}
	mac := "<dictionary> {\n  HTTPSEnable : 1\n  HTTPSPort : 8080\n  HTTPSProxy : 10.0.0.9\n  SOCKSEnable : 0\n}\n"
	cases := []struct{ name, got, want string }{
		{"windows", show(parseWindowsProxy(windows("0x1", "127.0.0.1:8080"))), "http://127.0.0.1:8080"},
		{"windows, off", show(parseWindowsProxy(windows("0x0", "127.0.0.1:8080"))), ""},
		{"windows, several", show(parseWindowsProxy(windows("0x1", "http=a:1;https=b:2"))), "http://b:2"},
		{"windows, socks", show(parseWindowsProxy(windows("0x1", "socks=c:3"))), "socks5://c:3"},
		{"mac", show(parseMacProxy(mac)), "http://10.0.0.9:8080"},
		{"mac, off", show(parseMacProxy("<dictionary> {\n  HTTPSEnable : 0\n}\n")), ""},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, c.got, c.want)
		}
	}
}

func show(u interface{ String() string }) string {
	defer func() { _ = recover() }() // a nil address prints as nothing
	return u.String()
}
