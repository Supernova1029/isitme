# isitme

[![CI](https://github.com/Supernova1029/isitme/actions/workflows/ci.yml/badge.svg)](https://github.com/Supernova1029/isitme/actions/workflows/ci.yml)
[![Latest release](https://img.shields.io/github/v/release/Supernova1029/isitme)](https://github.com/Supernova1029/isitme/releases/latest)
[![MIT license](https://img.shields.io/github/license/Supernova1029/isitme)](LICENSE)

The internet isn't working. Is it me? One command finds what is broken, from your Wi-Fi to the website, and says in plain words what to do about it.

```
$ isitme

  ok    Network   Wi-Fi, signal 81%
  ok    Router    192.168.1.1 answers in 3 ms
  FAIL  Internet  can't be reached
  FAIL  DNS       names can't be found
  FAIL  Websites  don't open

  It's probably your internet provider, not you.
  Your computer and router are fine. The break is between the router and the
  internet.

  What to do:
  1. Restart the modem and router: unplug them for 30 seconds, then wait 2
     minutes.
  2. Look at the modem. A red or blinking internet light means the line is
     down.
  3. Use mobile data to see if your provider reports an outage, or call them.
```

Or ask about one site that doesn't open:

```
$ isitme example.com
```

## Install

Download the file for your system from the [latest release](https://github.com/Supernova1029/isitme/releases/latest). It is one program with nothing to install. Rename it to `isitme` (`isitme.exe` on Windows) and put it in a folder on your PATH. On macOS and Linux, run `chmod +x isitme` first.

Get it while your internet still works.

Or, if you have [Go](https://go.dev) 1.22 or newer:

```
go install github.com/Supernova1029/isitme@latest
```

It doesn't need administrator rights, and it never changes a setting.

## What it can find

| Where | Problem |
|---|---|
| Your computer | Not connected, a wrong clock, a leftover proxy setting, a VPN that lets nothing through |
| Your network | A router that is down or gives out no address, weak or unreliable Wi-Fi, a login page you haven't seen |
| Your provider | The line is down or loses messages, or the DNS server is broken |
| In between | Something blocks websites or intercepts secure connections |
| One website | It is down, blocked, refuses connections, has an expired certificate, or doesn't exist |

In scripts, use the exit code: 0 if all is well, 1 if there is a problem, 2 if the command was wrong.

## What it connects to

Isitme has no server of its own and sends nothing about you anywhere. To test the connection, it contacts these well-known addresses, which see your IP address like any site you visit:

- `1.1.1.1`, `8.8.8.8` and `9.9.9.9`, run by Cloudflare, Google and Quad9
- The pages that Android, Windows and Firefox use to look for login pages
- The front pages of Google, Cloudflare and Wikipedia
- The site you ask about, whose name is also looked up at a public DNS server

## How it works

All checks run at the same time, so an answer usually takes 2 or 3 seconds, and longer when things are broken. The checks only collect facts. [`diagnose.go`](diagnose.go) then goes through them from your computer outwards and stops at the first broken thing, because everything after it fails too.

It is tested on networks that are broken on purpose: [`break-networks.sh`](break-networks.sh) makes small Linux networks with a dead router, a blocked DNS server, a login page and so on, and checks that isitme names the right cause.

## Limits

- It judges from your side only. If a site doesn't answer, it can't always tell whether the site is down or something blocks it, and then it tells you how to find out.
- Wi-Fi strength is missing on some systems. Windows only shows it when location access is on.
- It doesn't measure your speed.

## Contributing

Did it get something wrong? Please [open an issue](https://github.com/Supernova1029/isitme/issues/new/choose) with what it printed. See [CONTRIBUTING.md](CONTRIBUTING.md) to change the code.

## License

[MIT](LICENSE)
