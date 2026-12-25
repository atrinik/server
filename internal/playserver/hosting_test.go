package playserver

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/certificate"
	"github.com/atrinik/server/internal/certificate/certificatetest"
	"github.com/coder/websocket"
)

func listen(t *testing.T, address string) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	return listener
}

// raw sends a request as it is written, from an address of this computer.
func (harness *harness) raw(from, request string) (int, http.Header, string) {
	harness.Helper()
	dialer := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(from)}, Timeout: longTime}
	line, err := dialer.Dial("tcp", harness.address)
	if err != nil {
		harness.Fatal(err)
	}
	defer line.Close()
	_ = line.SetDeadline(time.Now().Add(longTime))
	_, _ = io.WriteString(line, request)
	response, err := http.ReadResponse(bufio.NewReader(line), nil)
	if err != nil {
		return 0, nil, "" // Cut without an answer.
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, response.Header, string(body)
}

func TestPlayWithACertificateThatIsRenewed(t *testing.T) {
	t.Parallel()
	folder, now := t.TempDir(), time.Now()
	first := certificatetest.Write(t, folder, 1, now.Add(-time.Hour), now.Add(time.Hour))
	files, err := certificate.Open(certificatetest.Paths(folder))
	if err != nil {
		t.Fatal(err)
	}
	harness := startWith(t, listen(t, "127.0.0.1:0"), func(options *Options) { options.Certificate = files.Get })
	connect := func(trusted *x509.Certificate, versions uint16) (*browser, error) {
		roots := x509.NewCertPool()
		roots.AddCert(trusted)
		client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "play.example", MaxVersion: versions}}}
		ctx, cancel := context.WithTimeout(t.Context(), longTime)
		defer cancel()
		socket, _, err := websocket.Dial(ctx, "wss://"+harness.address+Path, &websocket.DialOptions{HTTPClient: client, HTTPHeader: http.Header{"Origin": {testOrigin}}})
		return &browser{harness: harness, socket: socket}, err
	}
	enter := func(trusted *x509.Certificate, name string) *browser {
		t.Helper()
		browser, err := connect(trusted, 0)
		if err != nil {
			t.Fatal(err)
		}
		browser.send(hello())
		browser.next()
		browser.leavesOutLists = true
		browser.login(name)
		return browser
	}
	one := enter(first, "one")
	// The same over WebTransport, with an ordinary certificate.
	three := harness.over(overTransport)
	enterTransport := func(trusted *x509.Certificate, name string) *browser {
		t.Helper()
		client, _, err := three.dialTransport(testOrigin, trusted)
		if err != nil {
			t.Fatal(err)
		}
		browser := &browser{harness: harness, transport: client}
		browser.send(hello())
		browser.next()
		browser.leavesOutLists = true
		browser.login(name)
		return browser
	}
	playing := enterTransport(first, "three")
	roots := x509.NewCertPool()
	roots.AddCert(first)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "play.example"}, DisableKeepAlives: true}}
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+harness.address+InfoPath, nil)
	request.Header.Set("Origin", testOrigin)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if !strings.Contains(string(info), `"webtransport":{}`) { // Offered, and every browser knows the certificate.
		t.Error(string(info))
	}
	if _, err := connect(first, tls.VersionTLS12); err == nil {
		t.Error("old encryption is accepted")
	}
	if status, _, _ := harness.raw("127.0.0.1", "GET /v1/info HTTP/1.1\r\nHost: page.example\r\n\r\n"); status != http.StatusBadRequest {
		t.Error("answered without encryption:", status)
	}

	second := certificatetest.Write(t, folder, 2, now.Add(-time.Hour), now.Add(time.Hour))
	ctx, cancel := context.WithCancel(t.Context())
	renewed := make(chan struct{})
	go files.Watch(ctx, time.Millisecond, func(news certificate.News) {
		if news.Renewed {
			close(renewed)
		}
	})
	select {
	case <-renewed:
	case <-time.After(longTime):
		t.Fatal("the new certificate was not noticed")
	}
	cancel()
	enter(second, "two")
	if _, err := connect(first, 0); err == nil {
		t.Error("the old certificate is still in use")
	}
	enterTransport(second, "two")
	if _, _, err := harness.dialTransport(testOrigin, first); err == nil {
		t.Error("the old certificate is still in use for WebTransport")
	}
	playing.send(received())
	if message, err := playing.read(); err != nil || message.GetAliveCheck() == nil {
		t.Error("the certificate was replaced while somebody played, and now:", message, err)
	}
	// Whoever is connected stays.
	if message, err := one.read(); err != nil || message.GetAliveCheck() == nil {
		t.Error(message, err)
	}
}

func TestOnlyTheProxyMayConnect(t *testing.T) {
	t.Parallel()
	// Not only this computer: a proxy allows that.
	harness := startWith(t, listen(t, "0.0.0.0:0"), func(options *Options) {
		options.Proxies = []netip.Addr{netip.MustParseAddr("127.0.0.2")}
		options.Limits.PieceRequests, options.Limits.PieceRequestsPerSecond = 2, 1
	})
	_, port, _ := net.SplitHostPort(harness.address)
	harness.address = "127.0.0.1:" + port
	ask := func(from, host string, headers ...string) int {
		status, _, _ := harness.raw(from, "GET "+PiecesPath+strings.Repeat("0", 32)+" HTTP/1.1\r\nHost: "+host+"\r\n"+strings.Join(append(headers, "\r\n"), "\r\n"))
		return status
	}
	// Somebody else, whatever they say.
	for _, header := range []string{"X-Forwarded-For: 127.0.0.2", "Forwarded: for=127.0.0.2", "X-Real-IP: 127.0.0.2"} {
		if status := ask("127.0.0.1", "page.example", header); status != 0 {
			t.Error("a stranger got an answer:", status)
		}
	}
	if refused := harness.metric(`atrinik_limits_reached_total{limit="proxy-only"}`); refused != 3 {
		t.Error("strangers:", refused)
	}
	// The proxy has to say who asks, and to pass on Host unchanged.
	for _, headers := range [][]string{nil, {"X-Forwarded-For:"}, {"X-Forwarded-For: unknown"}, {"X-Forwarded-For: 192.0.2.1, "}, {"X-Real-IP: 192.0.2.1"}, {"X-Forwarded-For: 192.0.2.1:80"}} {
		if status := ask("127.0.0.2", "page.example", headers...); status != http.StatusBadRequest {
			t.Error(headers, status)
		}
	}
	if status := ask("127.0.0.2", "127.0.0.1:13327", "X-Forwarded-For: 192.0.2.99", "X-Forwarded-Host: page.example", "Forwarded: host=page.example"); status != http.StatusForbidden {
		t.Error("another Host:", status)
	}
	// What a player claims comes before what the proxy adds, and does not count.
	for index, want := range []int{404, 404, 429, 429} {
		forged := fmt.Sprintf("X-Forwarded-For: 198.51.100.%d", index)
		if status := ask("127.0.0.2", "page.example", forged+", 192.0.2.7"); status != want {
			t.Error(index, status)
		}
	}
	if status := ask("127.0.0.2", "page.example", "X-Forwarded-For: 203.0.113.1", "X-Forwarded-For: 192.0.2.7"); status != http.StatusTooManyRequests {
		t.Error("two headers:", status)
	}
	if status := ask("127.0.0.2", "page.example", "X-Forwarded-For: 192.0.2.8"); status != http.StatusNotFound {
		t.Error("another player:", status)
	}
	for _, once := range []string{"proxy.stranger", "proxy.no-address"} {
		if count := strings.Count(harness.log.String(), once); count != 1 {
			t.Error(once, "was logged", count, "times")
		}
	}
	for _, address := range []string{"127.0.0.1", "127.0.0.2", "192.0.2", "203.0.113", "198.51.100"} {
		if strings.Contains(harness.log.String(), address) {
			t.Error("an address is in the log")
		}
	}
}

func TestPlayBehindAProxy(t *testing.T) {
	t.Parallel()
	harness := startWith(t, listen(t, "127.0.0.1:0"), func(options *Options) {
		options.Proxies = []netip.Addr{netip.MustParseAddr("127.0.0.1")}
		options.Limits.ConnectionsPerAddress, options.Limits.WaitingPerAddress = 1, 1
	})
	connect := func(player string) *browser {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), longTime)
		defer cancel()
		socket, _, err := websocket.Dial(ctx, "ws://"+harness.address+Path, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {testOrigin}, "X-Forwarded-For": {player}}})
		if err != nil {
			t.Fatal(err)
		}
		return &browser{harness: harness, socket: socket}
	}
	// More than one address may have without a proxy.
	for number := range spareAddressConnections + 10 {
		browser := connect(fmt.Sprintf("192.0.2.%d", number))
		browser.send(hello())
		browser.next()
		browser.leavesOutLists = true
		if number < 2 {
			browser.login([]string{"one", "two"}[number])
		}
	}
	connect("198.51.100.1, 192.0.2.1").goodbye(playv1alpha1.Goodbye_REASON_SERVER_FULL)
	if _, response, err := harness.dial(testOrigin); err == nil || response == nil || response.StatusCode != http.StatusBadRequest {
		t.Error("a player without an address may connect")
	}
	_, _, info := harness.raw("127.0.0.1", "GET "+InfoPath+" HTTP/1.1\r\nHost: page.example\r\nOrigin: "+testOrigin+"\r\nX-Forwarded-For: 192.0.2.99\r\n\r\n")
	if !strings.Contains(info, "art_release") || strings.Contains(info, "webtransport") {
		t.Error("what a page behind a proxy is told:", info)
	}
}

// makePage makes a folder with a page, and secrets beside and inside it.
func makePage(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	for name, text := range map[string]string{
		"secret": "secret", "page/index.html": "<title>start</title>", "page/assets/a-1.js": "script", "page/assets/b.wasm": "wasm",
		"page/art/index.json": "{}", "page/.env": "secret", "page/.git/config": "secret", "page/art/.hidden": "secret", "page/odd.exe": "odd", "page/v1/secret": "secret",
		"page/large.ogg": strings.Repeat("0123456789", 100_000),
	} {
		name = filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(folder, "page")
}

func TestPage(t *testing.T) {
	t.Parallel()
	folder := makePage(t)
	if err := CheckPage(folder); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{filepath.Dir(folder), filepath.Join(folder, "missing"), filepath.Join(folder, "index.html")} {
		if CheckPage(wrong) == nil {
			t.Error("a folder without a page was accepted")
		}
	}
	harness := startWith(t, listen(t, "127.0.0.1:0"), func(options *Options) { options.Page = folder })
	here := func(request *http.Request) { request.Header.Del("Origin"); request.Host = "page.example" }
	for _, want := range []struct{ path, kind, cache, body string }{
		{"/", "text/html; charset=utf-8", "no-store", "<title>start</title>"},
		{"/?server=wss://page.example/v1/play", "text/html; charset=utf-8", "no-store", "<title>start</title>"},
		{"/index.html", "text/html; charset=utf-8", "no-store", "<title>start</title>"},
		{"/assets/a-1.js", "text/javascript; charset=utf-8", "public, max-age=31536000, immutable", "script"},
		{"/assets/b.wasm", "application/wasm", "public, max-age=31536000, immutable", "wasm"},
		{"/art/index.json", "application/json", "no-cache", "{}"},
		{"/odd.exe", "application/octet-stream", "no-cache", "odd"},
	} {
		response, body := harness.get(want.path, here)
		header := response.Header
		if response.StatusCode != http.StatusOK || string(body) != want.body || header.Get("Content-Type") != want.kind || header.Get("Cache-Control") != want.cache ||
			header.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(header.Get("Content-Security-Policy"), "frame-ancestors 'none'") || header.Get("Access-Control-Allow-Origin") != "" {
			t.Error(want.path, response.Status, header, string(body))
		}
		if wantsTime := want.cache != "no-store"; (header.Get("Last-Modified") != "") != wantsTime {
			t.Error(want.path, "Last-Modified:", header.Get("Last-Modified"))
		}
	}
	response, body := harness.get("/large.ogg", func(request *http.Request) { here(request); request.Header.Set("Range", "bytes=10-19") })
	if response.StatusCode != http.StatusPartialContent || string(body) != "0123456789" {
		t.Error(response.Status, len(body))
	}
	for name, check := range map[string]struct {
		status int
		change func(*http.Request)
	}{
		"another name":                 {http.StatusForbidden, func(request *http.Request) { request.Host = "other.example" }},
		"another port":                 {http.StatusForbidden, func(request *http.Request) { request.Host = "page.example:81" }},
		"the page's name as a header":  {http.StatusForbidden, func(request *http.Request) { request.Header.Set("X-Forwarded-Host", "page.example") }},
		"something other than reading": {http.StatusMethodNotAllowed, func(request *http.Request) { here(request); request.Method = http.MethodPost }},
		"only the head":                {http.StatusOK, func(request *http.Request) { here(request); request.Method = http.MethodHead }},
	} {
		if response, body := harness.get("/index.html", check.change); response.StatusCode != check.status || strings.Contains(string(body), "start") {
			t.Error(name, response.Status)
		}
	}
	// A new version can take the folder's place.
	if err := os.Rename(folder, folder+"-old"); err != nil {
		t.Fatal(err)
	}
	if response, _ := harness.get("/", here); response.StatusCode != http.StatusNotFound || response.Header.Get("Cache-Control") != "no-store" {
		t.Error(response.Status)
	}
	if err := os.Rename(makePage(t), folder); err != nil {
		t.Fatal(err)
	}
	if response, _ := harness.get("/", here); response.StatusCode != http.StatusOK {
		t.Error(response.Status)
	}
}

func TestNothingBesideThePage(t *testing.T) {
	t.Parallel()
	folder := makePage(t)
	secret := filepath.Join(filepath.Dir(folder), "secret")
	linked := os.Symlink(secret, filepath.Join(folder, "link.txt")) == nil // Windows may not allow it.
	if linked {
		if err := os.Symlink(filepath.Dir(folder), filepath.Join(folder, "up")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("index.html", filepath.Join(folder, "inside.html")); err != nil {
			t.Fatal(err)
		}
	}
	harness := startWith(t, listen(t, "127.0.0.1:0"), func(options *Options) { options.Page = folder })
	get := func(path string) (int, string) {
		status, _, body := harness.raw("127.0.0.1", "GET "+path+" HTTP/1.1\r\nHost: page.example\r\n\r\n")
		return status, body
	}
	for _, path := range []string{
		"/../secret", "/%2e%2e/secret", "/..%2fsecret", "/assets/../../secret", "/assets/%2e%2e/%2e%2e/secret", "/..%5csecret", `/..\secret`, "/assets/..%5c..%5csecret",
		"//secret", "/" + secret, "/%2f" + strings.TrimPrefix(filepath.ToSlash(secret), "/"), "/link.txt", "/up/secret", "/up/page/index.html",
		"/.env", "/.git/config", "/art/.hidden", "/%2eenv", "/./index.html", "/assets/../index.html", "/secret%00", "/index.html%00.js", "/index.html::$DATA", "/C:/secret", "/GIT~1/config",
		"/assets", "/assets/", "/art/", "/index.html/", "/missing", "/CON", "/v1/secret", "/v1/", "/v1/../secret", "*", "http://page.example/../secret",
	} {
		if status, body := get(path); status < 400 || status >= 500 || strings.Contains(body, "secret") || strings.Contains(body, "start") {
			t.Errorf("%s: %d %q", path, status, body)
		}
	}
	if linked {
		if status, body := get("/inside.html"); status != http.StatusOK || !strings.Contains(body, "start") {
			t.Error("a link inside the folder:", status)
		}
	}
	// Without a folder there is no page at all.
	if response, _ := start(t, nil).get("/", func(request *http.Request) { request.Host = "page.example" }); response.StatusCode != http.StatusNotFound {
		t.Error(response.Status)
	}
}

// Behind a proxy, connections are not counted by address, so this must be.
func TestOneAddressCannotHoldAllConnections(t *testing.T) {
	t.Parallel()
	folder := makePage(t)
	if err := os.WriteFile(filepath.Join(folder, "large.ogg"), make([]byte, 24<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	harness := startWith(t, listen(t, "127.0.0.1:0"), func(options *Options) {
		options.Page, options.Proxies = folder, []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	})
	ask := func(player string) (int, io.Closer) {
		t.Helper()
		line, err := net.Dial("tcp", harness.address)
		if err != nil {
			t.Fatal(err)
		}
		_ = line.SetDeadline(time.Now().Add(longTime))
		_, _ = io.WriteString(line, "GET /large.ogg HTTP/1.1\r\nHost: page.example\r\nX-Forwarded-For: "+player+"\r\n\r\n")
		response, err := http.ReadResponse(bufio.NewReader(line), nil) // Not the file itself.
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, line
	}
	for range addressPageDownloads {
		status, line := ask("192.0.2.1")
		defer line.Close()
		if status != http.StatusOK {
			t.Fatal(status)
		}
	}
	for player, want := range map[string]int{"192.0.2.1": http.StatusTooManyRequests, "192.0.2.2": http.StatusOK} {
		status, line := ask(player)
		_ = line.Close()
		if status != want {
			t.Error(player, status)
		}
	}
	if refused := harness.metric(`atrinik_limits_reached_total{limit="page-downloads"}`); refused != 1 {
		t.Error("refused:", refused)
	}
}

// The time to write counts for each part of a file.
func TestSlowBrowserGetsTheWholeFile(t *testing.T) {
	t.Parallel()
	folder := makePage(t)
	size := 24 << 20 // Far more than the computer keeps on the way.
	if err := os.WriteFile(filepath.Join(folder, "large.ogg"), make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		name  string
		sleep time.Duration // at first
		pause time.Duration // before each of 64 parts
		whole bool
	}{{"slow", 0, 110 * time.Millisecond, true}, {"asleep", 5 * time.Second, 0, false}} {
		t.Run(check.name, func(t *testing.T) {
			t.Parallel()
			harness := startWith(t, listen(t, "127.0.0.1:0"), func(options *Options) { options.Page = folder; options.Limits.Write = 2 * time.Second })
			line, err := net.Dial("tcp", harness.address)
			if err != nil {
				t.Fatal(err)
			}
			defer line.Close()
			_ = line.(*net.TCPConn).SetReadBuffer(64 << 10)
			_, _ = io.WriteString(line, "GET /large.ogg HTTP/1.1\r\nHost: page.example\r\n\r\n")
			response, err := http.ReadResponse(bufio.NewReader(line), nil)
			if err != nil {
				t.Fatal(err)
			}
			got, started := int64(0), time.Now()
			time.Sleep(check.sleep)
			for err == nil {
				time.Sleep(check.pause)
				var count int64
				count, err = io.CopyN(io.Discard, response.Body, int64(size/64))
				got += count
			}
			if (got == int64(size)) != check.whole {
				t.Errorf("%d bytes in %s: %v", got, time.Since(started), err)
			}
			if check.whole && time.Since(started) < 6*time.Second {
				t.Error("too quick to show anything")
			}
		})
	}
}
