package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"net"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// This file reads what the system's own commands print. The commands differ
// between systems and are started in system_*.go. Some print in the language
// of the computer, so nothing here relies on translated words.

// output runs a command and returns what it printed, even if it failed.
func output(patience time.Duration, name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	text, _ := exec.CommandContext(ctx, name, args...).Output()
	return string(text)
}

// pingMany sends several pings, a moment apart. It uses the ping command
// because sending pings directly needs administrator rights.
func pingMany(address string) pings {
	answers := make(chan time.Duration, pingCount)
	for i := 0; i < pingCount; i++ {
		go func(i int) {
			time.Sleep(time.Duration(i) * pingGap)
			took, ok := parsePing(output(3*time.Second, "ping", pingArgs(runtime.GOOS, address)...))
			if !ok {
				took = -1
			}
			answers <- took
		}(i)
	}
	result := pings{sent: pingCount}
	for i := 0; i < pingCount; i++ {
		if took := <-answers; took >= 0 {
			result.times = append(result.times, took)
		}
	}
	return result
}

func pingArgs(system, address string) []string {
	switch system {
	case "windows":
		return []string{"-n", "1", "-w", "1500", address}
	case "darwin":
		return []string{"-n", "-c", "1", "-W", "1500", address}
	}
	return []string{"-n", "-c", "1", "-W", "2", address}
}

var (
	pingAnswer = regexp.MustCompile(`(?i)\bttl=\d+`)
	pingTime   = regexp.MustCompile(`(?i)[=<]\s*(\d+(?:[.,]\d+)?)\s*ms`)
)

// parsePing looks for a TTL, which only a real answer has: on Windows the
// ping command also succeeds when a router says "host unreachable".
func parsePing(text string) (time.Duration, bool) {
	if !pingAnswer.MatchString(text) {
		return 0, false
	}
	match := pingTime.FindStringSubmatch(text)
	if match == nil {
		return 0, true
	}
	ms, _ := strconv.ParseFloat(strings.Replace(match[1], ",", ".", 1), 64)
	return time.Duration(ms * float64(time.Millisecond)), true
}

// parseWindowsRoutes finds the router in the output of "route print".
func parseWindowsRoutes(text string) string {
	best, router := -1, ""
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 5 || fields[0] != "0.0.0.0" || fields[1] != "0.0.0.0" || net.ParseIP(fields[2]) == nil {
			continue
		}
		metric, err := strconv.Atoi(fields[4])
		if err == nil && (best < 0 || metric < best) {
			best, router = metric, fields[2]
		}
	}
	return router
}

// parseLinuxRoutes finds the router in /proc/net/route, where addresses are
// written as hexadecimal numbers in the computer's own byte order.
func parseLinuxRoutes(text string) string {
	best, router := -1, ""
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 8 || fields[1] != "00000000" || fields[7] != "00000000" {
			continue
		}
		raw, err := hex.DecodeString(fields[2])
		metric, err2 := strconv.Atoi(fields[6])
		if err != nil || err2 != nil || len(raw) != 4 || fields[2] == "00000000" {
			continue
		}
		if best < 0 || metric < best {
			ip := make(net.IP, 4)
			binary.NativeEndian.PutUint32(ip, binary.BigEndian.Uint32(raw))
			best, router = metric, ip.String()
		}
	}
	return router
}

var macGateway = regexp.MustCompile(`(?m)^\s*gateway:\s*(\S+)`)

// parseMacRoute finds the router in the output of "route -n get default".
func parseMacRoute(text string) string {
	match := macGateway.FindStringSubmatch(text)
	if match == nil || net.ParseIP(match[1]) == nil {
		return ""
	}
	return match[1]
}

var percent = regexp.MustCompile(`:\s*(\d{1,3})\s*%`)

// parseWindowsWifi reads "netsh wlan show interfaces". The only percentage in
// it is the signal. Each connection has a block that names it.
func parseWindowsWifi(text, iface string) (bool, int) {
	text = strings.ReplaceAll(text, "\r", "")
	for _, block := range strings.Split(text, "\n\n") {
		named := false
		for _, line := range strings.Split(block, "\n") {
			if _, value, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(value) == iface {
				named = true
			}
		}
		if !named {
			continue
		}
		if match := percent.FindStringSubmatch(block); match != nil {
			signal, _ := strconv.Atoi(match[1])
			return true, signal
		}
		return true, 0
	}
	return false, 0
}

// parseLinuxWifi reads /proc/net/wireless.
func parseLinuxWifi(text, iface string) (bool, int) {
	for _, line := range strings.Split(text, "\n") {
		name, rest, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) != iface {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 3 {
			return true, 0
		}
		dbm, err := strconv.ParseFloat(strings.TrimSuffix(fields[2], "."), 64)
		if err != nil {
			return true, 0
		}
		return true, fromDBm(dbm)
	}
	return false, 0
}

var macSignal = regexp.MustCompile(`Signal / Noise:\s*(-\d+) dBm`)

// parseMacWifi reads "system_profiler SPAirPortDataType". The network in use
// comes before the other networks nearby.
func parseMacWifi(text, iface string) (bool, int) {
	_, block, ok := strings.Cut(text, "\n        "+iface+":")
	if !ok {
		return false, 0
	}
	block, _, _ = strings.Cut(block, "Other Local Wi-Fi Networks:")
	if match := macSignal.FindStringSubmatch(block); match != nil {
		dbm, _ := strconv.ParseFloat(match[1], 64)
		return true, fromDBm(dbm)
	}
	return true, 0
}

// fromDBm turns a signal strength into a percentage the way Windows does.
func fromDBm(dbm float64) int {
	if dbm >= 0 {
		return 0 // not a real reading
	}
	return int(min(100, max(1, 2*(dbm+100))))
}

// parseWindowsProxy reads the Internet Settings from the registry.
func parseWindowsProxy(text string) *url.URL {
	values := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		if fields := strings.Fields(line); len(fields) >= 3 {
			values[fields[0]] = strings.Join(fields[2:], " ")
		}
	}
	if values["ProxyEnable"] != "0x1" {
		return nil
	}
	server := values["ProxyServer"]
	if !strings.Contains(server, "=") {
		return proxyURL(server)
	}
	// One proxy for each kind of address, like http=host:port;https=host:port
	each := map[string]string{}
	for _, part := range strings.Split(server, ";") {
		kind, address, _ := strings.Cut(part, "=")
		each[strings.ToLower(strings.TrimSpace(kind))] = strings.TrimSpace(address)
	}
	if each["https"] != "" {
		return proxyURL(each["https"])
	}
	if each["http"] != "" {
		return proxyURL(each["http"])
	}
	if each["socks"] != "" {
		return proxyURL("socks5://" + each["socks"])
	}
	return nil
}

var macProxyLine = regexp.MustCompile(`(?m)^\s*(\w+)\s*:\s*(\S+)\s*$`)

// parseMacProxy reads the output of "scutil --proxy".
func parseMacProxy(text string) *url.URL {
	values := map[string]string{}
	for _, match := range macProxyLine.FindAllStringSubmatch(text, -1) {
		values[match[1]] = match[2]
	}
	for _, kind := range []string{"HTTPS", "HTTP", "SOCKS"} {
		if values[kind+"Enable"] != "1" || values[kind+"Proxy"] == "" {
			continue
		}
		address := net.JoinHostPort(values[kind+"Proxy"], values[kind+"Port"])
		if kind == "SOCKS" {
			address = "socks5://" + address
		}
		return proxyURL(address)
	}
	return nil
}

// proxyFromEnvironment reads the variables that command-line programs use.
func proxyFromEnvironment() *url.URL {
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if value := os.Getenv(name); value != "" {
			return proxyURL(value)
		}
	}
	return nil
}

func proxyURL(address string) *url.URL {
	if address == "" {
		return nil
	}
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" {
		return nil
	}
	return parsed
}
