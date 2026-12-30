#!/bin/bash
# Breaks networks on purpose and checks that isitme finds the cause.
#
# Each case gets a Linux network namespace: a small network of its own, with
# this computer as its router. Nothing outside of them is changed, apart from
# firewall rules for their addresses. Needs Linux, root and a connection:
#
#   CGO_ENABLED=0 go build && sudo ./break-networks.sh
set -u
cd "$(dirname "$0")"
results=$(mktemp -d)
sysctl -qw net.ipv4.ip_forward=1

# network NAME NUMBER makes a working network, 10.99.NUMBER.0/24.
network() {
	ip netns add "$1"
	ip link add "ii$2" type veth peer name eth0 netns "$1"
	ip addr add "10.99.$2.1/24" dev "ii$2"
	ip link set "ii$2" up
	ip -n "$1" addr add "10.99.$2.2/24" dev eth0
	ip -n "$1" link set lo up
	ip -n "$1" link set eth0 up
	ip -n "$1" route add default via "10.99.$2.1"
	iptables -w -t nat -A POSTROUTING -s "10.99.$2.0/24" ! -o "ii$2" -j MASQUERADE
	iptables -w -I FORWARD -i "ii$2" -j ACCEPT
	iptables -w -I FORWARD -o "ii$2" -j ACCEPT
	mkdir -p "/etc/netns/$1"
	echo "nameserver 8.8.8.8" > "/etc/netns/$1/resolv.conf"
}

# expect NAME EXIT "part of the headline" [arguments] runs isitme in it.
expect() {
	local name=$1 code=$2 want=$3 got
	shift 3
	ip netns exec "$name" env ${settings:-} ./isitme "$@" > "$results/$name" 2>&1
	got=$?
	if [ "$got" = "$code" ] && grep -qF "$want" "$results/$name"; then
		echo "pass  $name"
	else
		echo "FAIL  $name: exit $got, wanted $code and \"$want\""
		cat "$results/$name"
		touch "$results/failed"
	fi
}

network ii-works 1
network ii-site 2

network ii-unplugged 3
ip -n ii-unplugged link set eth0 down

network ii-no-address 4
ip -n ii-no-address addr flush dev eth0
ip -n ii-no-address addr add 169.254.7.7/16 dev eth0

network ii-provider-down 5
iptables -w -I FORWARD -i ii5 -j DROP

network ii-router-dead 6
iptables -w -I FORWARD -i ii6 -j DROP
iptables -w -I INPUT -i ii6 -j DROP

network ii-dns-down 7
echo "nameserver 10.99.7.1" > /etc/netns/ii-dns-down/resolv.conf

network ii-dns-blocked 8
iptables -w -I FORWARD -i ii8 -p udp --dport 53 -j DROP
iptables -w -I FORWARD -i ii8 -p tcp --dport 53 -j DROP

network ii-login-page 9
iptables -w -t nat -I PREROUTING -i ii9 -p tcp --dport 80 -j DNAT --to 10.99.9.1:8099
iptables -w -I INPUT -i ii9 -p tcp --dport 8099 -j ACCEPT
iptables -w -I FORWARD -i ii9 -p tcp --dport 443 -j DROP
python3 - <<'PY' &
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
class Login(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(302)
        self.send_header("Location", "http://login.hotel.example/start")
        self.end_headers()
    def log_message(self, *args): pass
ThreadingHTTPServer(("10.99.9.1", 8099), Login).serve_forever()
PY
login=$!

network ii-proxy 10
network ii-blocked-site 11
echo "0.0.0.0 example.com" > /etc/netns/ii-blocked-site/hosts

network ii-watch 12

# watch_break breaks a network while isitme watches it, and repairs it again.
watch_break() {
	local log=$results/ii-watch want
	ip netns exec ii-watch timeout -s TERM 60 ./isitme watch > "$log" 2>&1 &
	sleep 12
	iptables -w -I FORWARD -i ii12 -j DROP
	sleep 25
	iptables -w -D FORWARD -i ii12 -j DROP
	wait $!
	for want in "ok    Your internet is working." "DOWN  It's probably your internet provider" "back  after" "The connection broke once"; do
		if ! grep -qF "$want" "$log"; then
			echo "FAIL  ii-watch: wanted \"$want\""
			cat "$log"
			touch "$results/failed"
			return
		fi
	done
	echo "pass  ii-watch"
	cat "$log"
}

sleep 1
checks=()
check() { expect "$@" & checks+=($!); }
check ii-works 0 "Your internet is working."
check ii-site 1 "There is no site called no-such-site-zzqq.com." no-such-site-zzqq.com
check ii-unplugged 1 "isn't connected to a network"
check ii-no-address 1 "didn't give this computer an address"
check ii-provider-down 1 "It's probably your internet provider"
check ii-router-dead 1 "the router isn't answering"
check ii-dns-down 1 "It's the DNS server"
check ii-dns-blocked 1 "It's DNS: names"
check ii-login-page 1 "it wants you to log in first"
settings="HTTPS_PROXY=http://127.0.0.1:9" check ii-proxy 1 "a proxy that doesn't work"
check ii-blocked-site 1 "example.com is blocked" example.com
watch_break & checks+=($!)
wait "${checks[@]}"

kill "$login"
if [ -e "$results/failed" ]; then exit 1; fi
echo "All networks were diagnosed correctly."
