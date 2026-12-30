package main

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// newClient makes a client that ignores proxies unless it is given one.
func newClient(proxy *url.URL) *http.Client {
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: patience}).DialContext,
		TLSHandshakeTimeout: patience,
		DisableKeepAlives:   true,
	}
	if proxy != nil {
		transport.Proxy = http.ProxyURL(proxy)
	}
	return &http.Client{Transport: transport, Timeout: 2 * patience}
}

func get(client *http.Client, address string) (*http.Response, error) {
	request, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "isitme/"+version)
	return client.Do(request)
}

// portalCheck is a page with a known answer. Browsers and phones use the same
// ones: a different answer means that something else is answering, which is how
// the login page of a hotel or café works.
type portalCheck struct {
	url    string
	status int
	body   string
}

var portalChecks = []portalCheck{
	{"http://connectivitycheck.gstatic.com/generate_204", 204, ""},
	{"http://www.msftconnecttest.com/connecttest.txt", 200, "Microsoft Connect Test"},
	{"http://detectportal.firefox.com/success.txt", 200, "success"},
}

func checkWeb(client *http.Client, checks []portalCheck) webFacts {
	plain := *client
	plain.Timeout = patience
	plain.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	results := make(chan webFacts, len(checks))
	for _, check := range checks {
		go func(check portalCheck) { results <- checkPortal(&plain, check) }(check)
	}
	var found webFacts
	for range checks {
		result := <-results
		if result.works {
			return result
		}
		if result.portal && (!found.portal || found.login == "") {
			found = result
		}
	}
	return found
}

func checkPortal(client *http.Client, check portalCheck) webFacts {
	response, err := get(client, check.url)
	if err != nil {
		return webFacts{}
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	if response.StatusCode == check.status && strings.TrimSpace(string(body)) == check.body {
		found := webFacts{works: true}
		if date, err := http.ParseTime(response.Header.Get("Date")); err == nil {
			found.clockOff = time.Since(date)
		}
		return found
	}
	if response.StatusCode >= 500 {
		return webFacts{} // the page itself, or a proxy, is in trouble
	}
	found := webFacts{portal: true}
	if login, err := response.Location(); err == nil && (login.Scheme == "http" || login.Scheme == "https") {
		found.login = login.Scheme + "://" + login.Host
	}
	return found
}

var secureChecks = []string{"https://www.google.com/generate_204", "https://www.cloudflare.com/cdn-cgi/trace", "https://www.wikipedia.org/"}

func checkSecure(client *http.Client, addresses []string, patience time.Duration) secureFacts {
	quick := *client
	quick.Timeout = patience
	results := make(chan secureFacts, len(addresses))
	for _, address := range addresses {
		go func(address string) {
			response, err := get(&quick, address)
			if err != nil {
				results <- secureFacts{badCert: certError(err) != certFine}
				return
			}
			response.Body.Close()
			results <- secureFacts{works: true}
		}(address)
	}
	var found secureFacts
	for range addresses {
		result := <-results
		if result.works {
			return result
		}
		found.badCert = found.badCert || result.badCert
	}
	return found
}

func certError(err error) certProblem {
	var invalid x509.CertificateInvalidError
	var name x509.HostnameError
	var unknown x509.UnknownAuthorityError
	switch {
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return certExpired
	case errors.As(err, &name):
		return certWrongName
	case errors.As(err, &invalid), errors.As(err, &unknown):
		return certUntrusted
	}
	return certFine
}

// Windows has its own numbers for these two errors.
const (
	windowsReset   = syscall.Errno(10054)
	windowsRefused = syscall.Errno(10061)
)

func isRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, windowsRefused)
}

func isReset(err error) bool {
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, windowsReset)
}

// target is a site to check.
type target struct {
	host string
	url  string
}

func parseTarget(text string) (*target, error) {
	wrong := errors.New("\"" + text + "\" doesn't look like a site. Try something like: isitme github.com")
	address := text
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, wrong
	}
	if strings.ContainsAny(parsed.Hostname(), " \t\\") {
		return nil, wrong
	}
	parsed.User = nil
	parsed.Fragment = ""
	site := &target{host: strings.TrimSuffix(parsed.Hostname(), "."), url: parsed.String()}
	if site.isLocal() && !strings.Contains(text, "://") {
		site.url = strings.Replace(site.url, "https://", "http://", 1) // few local servers use https
	}
	return site, nil
}

func checkSite(site target, client *http.Client) *siteFacts {
	found := &siteFacts{target: site}
	if net.ParseIP(site.host) != nil {
		found.found, found.publicFound = true, true
	} else {
		findSite(found)
	}

	begin := time.Now()
	response, err := get(client, site.url)
	if err == nil {
		found.time = time.Since(begin)
		found.status = response.StatusCode
		response.Body.Close()
		return found
	}
	found.cert = certError(err)
	found.refused = isRefused(err)
	found.reset = isReset(err) || errors.Is(err, io.EOF)
	return found
}

// findSite looks the name up with the DNS server in use and a public one.
func findSite(found *siteFacts) {
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	type answer struct {
		real, any, missing, onlyIPv6 bool
	}
	lookUp := func(find ask, to chan answer) {
		addresses, err := find(ctx, found.host)
		var problem *net.DNSError
		to <- answer{
			real:     hasRealAddress(addresses),
			any:      len(addresses) > 0,
			onlyIPv6: len(addresses) > 0 && !hasIPv4(addresses),
			missing:  errors.Is(err, errNoSuchName) || errors.As(err, &problem) && problem.IsNotFound,
		}
	}
	ours, public := make(chan answer, 1), make(chan answer, 1)
	go lookUp(askSystem, ours)
	go lookUp(askPublic, public)
	a, b := <-ours, <-public
	found.found = a.any
	found.publicFound = b.real
	found.noSuchName = a.missing && b.missing
	found.onlyIPv6 = !a.any && b.onlyIPv6
	found.blockedName = a.any && !a.real && b.real
}
