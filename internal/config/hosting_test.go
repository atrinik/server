package config

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestHostingSettings(t *testing.T) {
	t.Parallel()
	const everywhere, here = "[::]:443", "127.0.0.1:13327"
	page := []string{"https://play.example.org"}
	certificate := HostingConfig{Certificate: "/etc/x/fullchain.pem", CertificateKey: "key.pem", Page: "page"}
	proxy := func(addresses ...string) HostingConfig { return HostingConfig{Proxies: addresses} }
	for _, check := range []struct {
		name    string
		listen  string
		origins []string
		hosting HostingConfig
		wrong   string
	}{
		{"nothing", here, nil, HostingConfig{}, ""},
		{"page here", here, nil, HostingConfig{Page: "page"}, ""},
		{"page elsewhere", everywhere, page, HostingConfig{Page: "page"}, "without a certificate"},
		{"certificate", everywhere, page, certificate, ""},
		{"certificate here", here, page, certificate, ""},
		{"page without encryption", everywhere, []string{page[0], "http://play.example.org"}, certificate, "https://"},
		{"page without encryption at a proxy", here, []string{"http://192.0.2.1"}, proxy("127.0.0.1"), "https://"},
		{"page of the player's own computer", everywhere, []string{page[0], "http://localhost:5173", "http://[::1]"}, certificate, ""},
		{"certificate without a page", everywhere, nil, certificate, "-allow-origin"},
		{"certificate without a key", everywhere, page, HostingConfig{Certificate: "x"}, "needs its key"},
		{"key without a certificate", everywhere, page, HostingConfig{CertificateKey: "x"}, "needs its key"},
		{"impossible path", here, nil, HostingConfig{Page: "a\x00b"}, "path"},
		{"name to listen on", "play.example.org:443", page, certificate, "IP address"},
		{"proxy", "0.0.0.0:80", page, proxy("192.0.2.10", "2001:db8::1"), ""},
		{"proxy here", here, page, proxy("127.0.0.1", "::1"), ""},
		{"proxy here by name", "localhost:1", page, proxy("127.0.0.1"), ""},
		{"proxy without a page", here, nil, proxy("127.0.0.1"), "-allow-origin"},
		{"proxy that cannot get here", here, page, proxy("192.0.2.10"), "another computer"},
		{"proxy and certificate", everywhere, page, HostingConfig{Certificate: "x", CertificateKey: "y", Proxies: []string{"192.0.2.10"}}, "not both"},
		{"too many", everywhere, page, proxy(slices.Repeat([]string{"192.0.2.10"}, 9)...), "too many"},
		{"no address", everywhere, page, proxy(""), "one IP address"},
		{"name", everywhere, page, proxy("proxy.example.org"), "one IP address"},
		{"range", everywhere, page, proxy("192.0.2.0/24"), "one IP address"},
		{"port", everywhere, page, proxy("192.0.2.10:80"), "one IP address"},
		{"everybody", everywhere, page, proxy("0.0.0.0"), "one IP address"},
		{"everybody with IPv6", everywhere, page, proxy("::"), "one IP address"},
		{"everybody, hidden", everywhere, page, proxy("::ffff:0.0.0.0"), "one IP address"},
	} {
		configuration := Default()
		configuration.ListenAddress, configuration.Play.AllowedOrigins, configuration.Hosting = check.listen, check.origins, check.hosting
		err := configuration.Validate()
		if (err == nil) != (check.wrong == "") || (err != nil && !strings.Contains(err.Error(), check.wrong)) {
			t.Errorf("%s: %v", check.name, err)
		}
	}
	if got := proxy("::ffff:192.0.2.10", "::1").ProxyAddresses(); !slices.Equal(got, []netip.Addr{netip.MustParseAddr("192.0.2.10"), netip.IPv6Loopback()}) {
		t.Error(got)
	}
	configuration := Default()
	if !configuration.Hosting.OffersWebTransport() {
		t.Error("WebTransport must be offered unless something speaks against it")
	}
	configuration.Hosting.Proxies = []string{"127.0.0.1"}
	if configuration.Hosting.OffersWebTransport() {
		t.Error("a proxy does not pass on WebTransport")
	}
	configuration.Hosting = certificate
	if configuration.Redacted().Hosting.Page != "page" {
		t.Error("the settings are not shown")
	}
}
