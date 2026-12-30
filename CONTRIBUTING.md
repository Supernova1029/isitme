# Contributing

Thanks for helping out.

**Did isitme blame the wrong thing?** That is the most useful bug report there is. [Open an issue](https://github.com/Supernova1029/isitme/issues/new/choose) with what it printed and what was really wrong. For a big change, please open one before writing the code.

## Changing the code

You need [Go](https://go.dev) 1.22 or newer.

```
git clone https://github.com/Supernova1029/isitme
cd isitme
go build
go test ./...
```

| File | What is in it |
|---|---|
| `main.go` | The command line |
| `collect.go` | Runs the checks: routes, connections and DNS |
| `dns.go` | Asks a public DNS server directly |
| `web.go` | Checks websites, login pages and certificates |
| `system.go` | Reads the output of system commands, such as `ping` |
| `system_*.go` | Starts the commands that differ between systems |
| `facts.go` | What the checks found |
| `diagnose.go` | Turns the facts into an answer and advice |
| `screen.go` | Prints it |
| `watch.go` | Keeps looking at the connection and lists its breaks |

To add a problem that isitme should recognise, add the facts it needs, a case in `diagnose.go`, and a test in `diagnose_test.go`. If it can be imitated on Linux, add it to `break-networks.sh` too.

Before opening a pull request:

- Run `gofmt -w .`, `go vet ./...` and `go test ./...`.
- Write answers for someone who has never heard of DNS.
- Use only the standard library. Having no dependencies is a goal of this project.
