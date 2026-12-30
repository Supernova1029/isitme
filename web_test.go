package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func serve(t *testing.T, handler http.HandlerFunc) string {
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

func TestCheckWeb(t *testing.T) {
	expected := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("success\n")) })
	login := serve(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://login.hotel.example/start?user=1", http.StatusFound)
	})
	page := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<h1>Please log in</h1>")) })
	broken := serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(502) })
	late := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
		w.Write([]byte("success"))
	})

	check := func(addresses ...string) webFacts {
		var checks []portalCheck
		for _, address := range addresses {
			checks = append(checks, portalCheck{address, 200, "success"})
		}
		return checkWeb(newClient(nil), checks)
	}
	if got := check(expected); !got.works || got.portal || got.clockOff.Abs() > time.Minute {
		t.Errorf("expected page: %+v", got)
	}
	if got := check(login, page); got.works || !got.portal || got.login != "http://login.hotel.example" {
		t.Errorf("login page: %+v", got)
	}
	if got := check(page); !got.portal || got.login != "" {
		t.Errorf("page in place: %+v", got)
	}
	if got := check(login, expected); !got.works {
		t.Errorf("one right answer is enough: %+v", got)
	}
	if got := check(broken); got.works || got.portal {
		t.Errorf("a server error isn't a login page: %+v", got)
	}
	if got := check(late); got.clockOff > -59*time.Minute || got.clockOff < -61*time.Minute {
		t.Errorf("clock: %+v", got)
	}
}

func TestCheckSecure(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	if got := checkSecure(newClient(nil), []string{server.URL}, patience); got.works || !got.badCert {
		t.Errorf("unknown certificate: %+v", got)
	}
	if got := checkSecure(server.Client(), []string{server.URL}, patience); !got.works {
		t.Errorf("trusted certificate: %+v", got)
	}
}

func TestCheckSite(t *testing.T) {
	visit := func(address string) *siteFacts {
		site, err := parseTarget(address)
		if err != nil {
			t.Fatal(err)
		}
		return checkSite(*site, newClient(nil))
	}
	if got := visit(serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })); got.status != 503 {
		t.Errorf("error: %+v", got)
	}

	secure := httptest.NewTLSServer(http.NotFoundHandler())
	defer secure.Close()
	if got := visit(secure.URL); got.cert != certUntrusted {
		t.Errorf("untrusted: %+v", got)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := "http://" + listener.Addr().String()
	listener.Close()
	if got := visit(address); !got.refused {
		t.Errorf("refused: %+v", got)
	}

	cutter, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer cutter.Close()
	go func() {
		for {
			conn, err := cutter.Accept()
			if err != nil {
				return
			}
			conn.Read(make([]byte, 1))
			conn.(*net.TCPConn).SetLinger(0) // closes with a reset
			conn.Close()
		}
	}()
	if got := visit("http://" + cutter.Addr().String()); !got.reset {
		t.Errorf("reset: %+v", got)
	}
}

func TestParseTarget(t *testing.T) {
	for text, want := range map[string]target{
		"github.com":                    {"github.com", "https://github.com"},
		"localhost:3000":                {"localhost", "http://localhost:3000"},
		"http://example.com/a?b=c#part": {"example.com", "http://example.com/a?b=c"},
		"https://me:secret@example.com": {"example.com", "https://example.com"},
	} {
		if got, err := parseTarget(text); err != nil || *got != want {
			t.Errorf("%q: got %v, %v", text, got, err)
		}
	}
	for _, text := range []string{"", "not a site", "ftp://example.com", "https://", "C:\\file"} {
		if got, err := parseTarget(text); err == nil {
			t.Errorf("%q was accepted as %v", text, got)
		}
	}
}
