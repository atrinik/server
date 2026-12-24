package config

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

const maximumProxies = 8

// HostingConfig says how players on other computers reach the server. Without
// a certificate or a proxy, they cannot.
type HostingConfig struct {
	// Certificate and CertificateKey are files in PEM.
	Certificate    string `json:"certificate"`
	CertificateKey string `json:"certificate_key"`
	// Proxies are the addresses of the web proxy that encrypts instead.
	Proxies []string `json:"proxies"`
	// WebTransport offers that beside WebSockets, on the UDP port with the
	// number of the listen address. A proxy does not pass it on.
	WebTransport bool `json:"webtransport"`
	// Page is the folder with the web client.
	Page string `json:"page"`
}

func (hosting HostingConfig) validate(listenAddress string, origins []string) error {
	for _, path := range []string{hosting.Certificate, hosting.CertificateKey, hosting.Page} {
		if len(path) > 4_096 || strings.ContainsRune(path, 0) {
			return errors.New("the path of the certificate, its key or the page is not usable")
		}
	}
	if (hosting.Certificate == "") != (hosting.CertificateKey == "") {
		return errors.New("a certificate needs its key, and a key its certificate")
	}
	hasCertificate, hasProxy := hosting.Certificate != "", len(hosting.Proxies) > 0
	if hasCertificate && hasProxy {
		return errors.New("either the server has a certificate or the proxy has one, not both")
	}
	listen, err := netip.ParseAddrPort(listenAddress)
	isLocal := strings.HasPrefix(listenAddress, "localhost:") || (err == nil && listen.Addr().Unmap().IsLoopback())
	if err != nil && !isLocal {
		return errors.New("the listen address must be an IP address and a port, such as [::]:443")
	}
	if !isLocal && !hasCertificate && !hasProxy {
		return errors.New("without a certificate or a proxy the server can only listen on this computer, such as 127.0.0.1")
	}
	if (hasCertificate || hasProxy) && len(origins) == 0 {
		return errors.New("a certificate or a proxy needs the address of the page: -allow-origin https://play.example.org")
	}
	if hasCertificate || hasProxy {
		for _, origin := range origins {
			// Only a page of the player's own computer needs no encryption.
			if page, err := url.Parse(origin); err == nil && page.Scheme == "http" && !isThisComputer(page.Hostname()) {
				return errors.New("a page for other computers must be allowed with https://, or passwords could cross the network unprotected")
			}
		}
	}
	if len(hosting.Proxies) > maximumProxies {
		return errors.New("there are too many proxy addresses")
	}
	for _, proxy := range hosting.Proxies {
		address, err := netip.ParseAddr(proxy)
		if err != nil || address.Zone() != "" || address.Unmap().IsUnspecified() || address.Unmap().IsMulticast() {
			return errors.New("a proxy must be one IP address, such as 192.0.2.10, without a port or a range")
		}
		if isLocal && !address.Unmap().IsLoopback() {
			return errors.New("the proxy is on another computer, so it cannot reach an address of this computer only")
		}
	}
	return nil
}

func isThisComputer(host string) bool {
	address, err := netip.ParseAddr(host)
	return host == "localhost" || (err == nil && address.Unmap().IsLoopback())
}

// OffersWebTransport says whether browsers can use it.
func (hosting HostingConfig) OffersWebTransport() bool {
	return hosting.WebTransport && len(hosting.Proxies) == 0
}

// ProxyAddresses returns the proxy's addresses. The settings must be valid.
func (hosting HostingConfig) ProxyAddresses() []netip.Addr {
	var addresses []netip.Addr
	for _, proxy := range hosting.Proxies {
		addresses = append(addresses, netip.MustParseAddr(proxy).Unmap())
	}
	return addresses
}
