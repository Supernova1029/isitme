// Isitme finds out why the internet isn't working and says it in plain words.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
)

// version is set when a release is built.
var version = "dev"

const usage = `Isitme finds out why the internet isn't working.

  isitme              checks your connection, step by step
  isitme github.com   checks whether a site is down, or it's just you
  isitme watch        keeps watching, and writes down when the connection breaks

  -version            shows the version

It exits with 0 if all is well, 1 if it found a problem, and 2 if it was
used wrongly.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out *os.File, errOut io.Writer) int {
	flags := flag.NewFlagSet("isitme", flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprint(errOut, usage) }
	showVersion := flags.Bool("version", false, "")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintln(out, "isitme", version)
		return 0
	}
	if flags.Arg(0) == "watch" {
		if flags.NArg() > 1 {
			fmt.Fprintln(errOut, "Watch looks at your whole connection, not at one site. Use it like this: isitme watch")
			return 2
		}
		return watch(out)
	}
	if flags.NArg() > 1 {
		fmt.Fprintln(errOut, "Give one site at a time, like this: isitme github.com")
		return 2
	}

	var site *target
	if flags.NArg() == 1 {
		var err error
		if site, err = parseTarget(flags.Arg(0)); err != nil {
			fmt.Fprintln(errOut, err)
			return 2
		}
	}

	screen := newScreen(out)
	screen.waiting("Checking, this takes a few seconds...")
	found := collect(site)
	result := diagnose(found, runtime.GOOS)
	screen.show(steps(found), result)
	if result.level == bad {
		return 1
	}
	return 0
}
