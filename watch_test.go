package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var (
	fine         = finding{}
	routerDown   = finding{diagnosis{level: bad, headline: "It's the router.", fixes: []string{"Restart it."}}, true}
	providerDown = finding{diagnosis{level: bad, headline: "It's the provider.", fixes: []string{"Call them."}}, true}
)

// tape plays a connection to a watcher, without waiting for real time.
type tape struct {
	*watcher
	t    *testing.T
	file *os.File
	now  time.Time
	next finding // what a thorough check finds
}

func play(t *testing.T, first finding) *tape {
	file, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	p := &tape{t: t, file: file, now: time.Date(2026, 12, 31, 22, 0, 0, 0, time.UTC), next: first}
	p.watcher = newWatcher(&screen{out: file}, func() finding { return p.next }, p.now)
	p.start(<-p.finding)
	return p
}

// see plays one look, some seconds after the one before. It lets a thorough
// check finish first, so that the order of things is always the same.
func (p *tape) see(seconds int, s state) {
	for p.finding != nil && len(p.finding) == 0 {
		time.Sleep(time.Millisecond)
	}
	p.now = p.now.Add(time.Duration(seconds) * time.Second)
	p.tick(p.now, s)
}

func (p *tape) printed() string {
	p.stop(p.now)
	text, err := os.ReadFile(p.file.Name())
	if err != nil {
		p.t.Fatal(err)
	}
	return string(text)
}

func (p *tape) expect(breaks int, wanted ...string) {
	p.t.Helper()
	text := p.printed()
	if len(p.past) != breaks {
		p.t.Errorf("%d breaks, wanted %d", len(p.past), breaks)
	}
	for _, want := range wanted {
		if !strings.Contains(text, want) {
			p.t.Errorf("%q is missing", want)
		}
	}
	if p.t.Failed() {
		p.t.Log(text)
	}
}

func TestWatchNothingHappens(t *testing.T) {
	p := play(t, fine)
	p.see(5, up)
	p.see(5, up)
	p.expect(0, "Your internet is working.", "Watched for 10 s. The connection didn't break.")
}

func TestWatchBreaks(t *testing.T) {
	p := play(t, fine)
	p.see(5, up)
	p.next = routerDown
	p.see(5, down)
	p.see(5, down)
	p.see(5, up)
	p.next = providerDown
	p.see(5, down)
	p.see(55, down)
	p.see(30, up)
	p.expect(2,
		"31 Dec 22:00:10  DOWN  It's the router.",
		"31 Dec 22:00:20  back  after 10 s",
		"31 Dec 22:01:50  back  after 1 min 25 s",
		"The connection broke 2 times, for 1 min 35 s in all.\n  The longest break took 1 min 25 s.",
		"once      1 min 25 s   It's the provider.\n  once      10 s         It's the router.",
		"1. Call them.")
}

func TestWatchShortBreak(t *testing.T) {
	p := play(t, fine)
	p.see(5, down) // by the time of the thorough check, all is well again
	p.see(5, up)
	p.expect(1, "Nothing could be reached.", "after 5 s", "Too short to find the cause.")
}

func TestWatchOnlyWebsitesFailForAMoment(t *testing.T) {
	p := play(t, fine)
	p.see(5, doubtful)
	p.see(5, up)
	p.expect(0, "didn't break")
}

func TestWatchKeepsLookingForTheCause(t *testing.T) {
	p := play(t, fine)
	p.see(5, down)
	p.see(5, down) // finds nothing, so it looks again
	p.next = providerDown
	p.see(5, down)
	p.see(5, down)
	p.see(5, down)
	p.see(5, up)
	p.expect(1, "22:00:05  DOWN  It's the provider.", "after 25 s")
}

func TestWatchStartsAndStopsBroken(t *testing.T) {
	p := play(t, routerDown)
	p.see(5, down)
	p.expect(1, "22:00:00  DOWN  It's the router.", "broke once, for 5 s.", "It is still down.")
}

func TestWatchSleepingComputer(t *testing.T) {
	p := play(t, fine)
	p.see(5, up)
	p.see(7200, down) // Wi-Fi needs a moment after waking up
	p.see(5, down)
	p.see(5, up)
	p.expect(0, "The computer slept for 2 h 0 min.", "Watched for 15 s.")
}

func TestWatchSleepEndsABreak(t *testing.T) {
	p := play(t, fine)
	p.next = routerDown
	p.see(5, down)
	p.see(5, down)
	p.see(7200, up)
	p.expect(1, "broke once, for 5 s.")
}

func TestSpan(t *testing.T) {
	for d, want := range map[time.Duration]string{
		400 * time.Millisecond:   "0 s",
		59600 * time.Millisecond: "1 min 0 s",
		146 * time.Second:        "2 min 26 s",
		11400 * time.Second:      "3 h 10 min",
	} {
		if got := span(d); got != want {
			t.Errorf("span(%v) = %q, wanted %q", d, got, want)
		}
	}
}
