package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"sync"
	"syscall"
	"time"
)

const (
	probeGap      = 5 * time.Second // between two looks at a working connection
	probeGapDown  = 2 * time.Second // the same, while it is broken
	probePatience = 3 * time.Second
	asleep        = time.Minute      // a gap this long means the computer slept
	wakingUp      = 30 * time.Second // time to reconnect after sleeping
)

// watch looks at the connection until it is told to stop.
func watch(out *os.File) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	screen := newScreen(out)
	screen.line("")
	screen.line("  Watching your connection. Leave this open, and press Ctrl+C to stop.")
	screen.line("")
	screen.status("Checking...")

	probe := newProber()
	w := newWatcher(screen, probe.explain, wallClock())
	select {
	case first := <-w.finding:
		w.start(first)
	case <-ctx.Done():
	}
	for ctx.Err() == nil {
		at := wallClock()
		seen := make(chan state, 1)
		go func() { seen <- probe.look() }()
		select {
		case s := <-seen:
			w.tick(at, s)
		case <-ctx.Done():
			continue
		}
		gap := probeGap
		if w.current != nil {
			gap = probeGapDown
		}
		select {
		case <-time.After(gap):
		case <-ctx.Done():
		}
	}
	w.stop(wallClock())
	if len(w.past) > 0 {
		return 1
	}
	return 0
}

// wallClock leaves out Go's second, internal clock, because that one stands
// still on some systems while the computer sleeps.
func wallClock() time.Time { return time.Now().Round(0) }

// state is what one look at the connection shows.
type state int

const (
	up       state = iota
	doubtful       // servers can be reached, but websites don't open
	down           // nothing can be reached
)

// prober takes quick looks at the connection, and thorough ones when asked.
type prober struct {
	mu     sync.Mutex
	client *http.Client
	direct bool // servers can be reached without a proxy when all is well
	turn   int
}

func newProber() *prober { return &prober{client: newClient(nil), direct: true} }

// look opens one website, a different one each time. Only if that doesn't work
// at once does it try more.
func (p *prober) look() state {
	p.mu.Lock()
	client, direct := p.client, p.direct
	p.turn++
	site := secureChecks[p.turn%len(secureChecks)]
	p.mu.Unlock()

	quick := *client
	opened := make(chan bool, 1)
	go func() { opened <- checkSecure(&quick, []string{site}, probePatience).works }()
	select {
	case ok := <-opened:
		if ok {
			return up
		}
		opened <- false
	case <-time.After(time.Second):
	}
	reached, _ := reachAny(knownServers, probePatience-time.Second)
	if <-opened {
		return up
	}
	if direct && !reached {
		return down
	}
	if checkSecure(&quick, secureChecks, probePatience).works {
		return up // it was only that one site
	}
	return doubtful
}

// finding is the outcome of a thorough check.
type finding struct {
	diagnosis
	broken bool
}

func (p *prober) explain() finding {
	f := collect(nil)
	client := newClient(nil)
	if f.proxyWorks {
		client = newClient(systemProxy())
	}
	p.mu.Lock()
	p.client = client
	p.direct = f.internet || !f.secure.works && !f.proxyWorks
	p.mu.Unlock()
	problem, broken := connectionProblem(f, runtime.GOOS)
	return finding{problem, broken}
}

// outage is a time when the connection was broken.
type outage struct {
	begin, end time.Time
	cause      diagnosis
	known      bool // the cause was found
	sure       bool // nothing could be reached, so it was broken for certain
}

func (o outage) took() time.Duration { return o.end.Sub(o.begin) }

var unexplained = diagnosis{
	level:    bad,
	headline: "Too short to find the cause.",
	fixes: []string{
		"If you use Wi-Fi, try a cable for a while. If the breaks stop, the Wi-Fi is the cause.",
		"Keep watching. A longer break gives isitme the time to find the cause.",
	},
}

// watcher turns looks at the connection into a list of outages.
type watcher struct {
	screen  *screen
	explain func() finding
	finding chan finding // the thorough check that is running, if any

	began, last time.Time
	slept       time.Duration
	ignoreUntil time.Time // the computer just woke up
	current     *outage
	past        []outage
}

func newWatcher(s *screen, explain func() finding, now time.Time) *watcher {
	w := &watcher{screen: s, explain: explain, began: now, last: now}
	w.investigate()
	return w
}

// investigate starts a thorough check. It takes a few seconds, so the quick
// looks go on in the meantime, to see when the connection comes back.
func (w *watcher) investigate() {
	result := make(chan finding, 1)
	w.finding = result
	explain := w.explain
	go func() { result <- explain() }()
}

func (w *watcher) start(first finding) {
	w.finding = nil
	if !first.broken {
		w.event(w.began, "32", "ok  ", "Your internet is working.")
		return
	}
	w.current = &outage{begin: w.began}
	w.learn(first)
}

func (w *watcher) tick(at time.Time, s state) {
	if gap := at.Sub(w.last); gap > asleep {
		w.woke(at, gap)
	}
	w.last = at
	if w.current == nil {
		if s == up || at.Before(w.ignoreUntil) {
			w.showStatus(at)
			return
		}
		w.current = &outage{begin: at}
		w.investigate()
	}

	w.current.sure = w.current.sure || s == down
	if w.finding != nil {
		if s == up {
			w.learn(<-w.finding)
		} else {
			w.learnIfReady()
		}
	}
	if s == up {
		w.finish(at)
	} else if w.finding == nil && !w.current.known {
		w.investigate()
	}
	w.showStatus(at)
}

func (w *watcher) learnIfReady() {
	select {
	case found := <-w.finding:
		w.learn(found)
	default:
	}
}

func (w *watcher) learn(found finding) {
	w.finding = nil
	if found.broken {
		w.current.known, w.current.cause = true, found.diagnosis
		w.event(w.current.begin, "31", "DOWN", found.headline)
	}
}

// finish ends the current outage. If websites failed for a moment but the
// thorough check found nothing wrong, it wasn't one.
func (w *watcher) finish(at time.Time) {
	if w.record(at) {
		w.event(at, "32", "back", "after "+span(w.past[len(w.past)-1].took()))
	}
}

func (w *watcher) record(at time.Time) bool {
	o := *w.current
	w.current, w.finding = nil, nil
	if !o.known {
		if !o.sure {
			return false
		}
		o.cause = unexplained
		w.event(o.begin, "31", "DOWN", "Nothing could be reached.")
	}
	o.end = at
	w.past = append(w.past, o)
	return true
}

// woke leaves the time that the computer slept out of everything.
func (w *watcher) woke(at time.Time, gap time.Duration) {
	if w.current != nil {
		w.record(w.last)
	}
	w.slept += gap
	w.ignoreUntil = at.Add(wakingUp)
	w.event(at, "2", "-   ", "The computer slept for "+span(gap)+".")
}

func (w *watcher) event(at time.Time, colour, mark, text string) {
	w.screen.line(fmt.Sprintf("  %s  %s  %s", at.Format("_2 Jan 15:04:05"), w.screen.paint(colour, mark), text))
}

func (w *watcher) showStatus(now time.Time) {
	text := "Working. "
	if w.current != nil {
		text = "Down for " + span(now.Sub(w.current.begin)) + ". "
	}
	w.screen.status(text + "Watched for " + span(now.Sub(w.began)-w.slept) + ", breaks so far: " + fmt.Sprint(len(w.past)))
}

// stop prints the summary.
func (w *watcher) stop(at time.Time) {
	stillDown := false
	if w.current != nil {
		if w.finding != nil {
			w.learnIfReady()
		}
		stillDown = w.record(at)
	}
	say := func(text string) { w.screen.line(wrap(text, "  ", "  ")) }

	w.screen.line("")
	watched := "Watched for " + span(at.Sub(w.began)-w.slept)
	if len(w.past) == 0 {
		say(watched + ". The connection didn't break.")
		say("Breaks shorter than about 10 seconds can be missed.")
		w.screen.line("")
		return
	}

	var total, longest time.Duration
	for _, o := range w.past {
		total += o.took()
		longest = max(longest, o.took())
	}
	text := fmt.Sprintf("%s. The connection broke %s, for %s", watched, often(len(w.past)), span(total))
	if len(w.past) > 1 {
		text += " in all. The longest break took " + span(longest)
	}
	say(text + ".")
	if stillDown {
		say("It is still down.")
	}

	causes := byCause(w.past)
	w.screen.line("")
	for _, c := range causes {
		w.screen.line(fmt.Sprintf("  %-9s %-12s %s", often(c.count), span(c.total), c.headline))
	}
	w.screen.line("\n  What to do:")
	for i, fix := range causes[0].fixes {
		w.screen.line(wrap(fix, fmt.Sprintf("  %d. ", i+1), "     "))
	}
	w.screen.line("")
}

type causeTotal struct {
	diagnosis
	count int
	total time.Duration
}

// byCause adds up the outages with the same cause, the longest first.
func byCause(all []outage) []causeTotal {
	var list []causeTotal
	place := map[string]int{}
	for _, o := range all {
		i, seen := place[o.cause.headline]
		if !seen {
			i = len(list)
			place[o.cause.headline] = i
			list = append(list, causeTotal{diagnosis: o.cause})
		}
		list[i].count++
		list[i].total += o.took()
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].total > list[j].total })
	return list
}

func often(n int) string {
	if n == 1 {
		return "once"
	}
	return fmt.Sprintf("%d times", n)
}

// span writes a duration the way people say it.
func span(d time.Duration) string {
	seconds := int(d.Round(time.Second).Seconds())
	switch {
	case seconds < 60:
		return fmt.Sprintf("%d s", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%d min %d s", seconds/60, seconds%60)
	}
	return fmt.Sprintf("%d h %d min", seconds/3600, seconds%3600/60)
}
