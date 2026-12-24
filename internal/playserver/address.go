package playserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"github.com/atrinik/server/internal/limit"
)

var errNoAddress = errors.New("nobody said whose request this is")

// isProxy says whether the operator named this address as the proxy.
func (server *Server) isProxy(address netip.Addr) bool {
	return slices.Contains(server.options.Proxies, address.Unmap().WithZone(""))
}

// source is whom the limits count. Behind a proxy, that is the last address in
// X-Forwarded-For, which the proxy itself wrote: those before it are only what
// the browser claimed. Without a proxy the header means nothing.
func (server *Server) source(request *http.Request) (netip.Prefix, error) {
	if len(server.options.Proxies) == 0 {
		remote, err := netip.ParseAddrPort(request.RemoteAddr)
		return limit.Address(remote.Addr()), err
	}
	lines := request.Header.Values("X-Forwarded-For")
	if len(lines) > 0 {
		last := lines[len(lines)-1]
		last = strings.TrimSpace(last[strings.LastIndexByte(last, ',')+1:])
		if address, err := netip.ParseAddr(last); err == nil {
			return limit.Address(address), nil
		}
	}
	server.silentProxy.Do(func() {
		server.options.Logger.Event(context.Background(), slog.LevelWarn, "network", "proxy.no-address",
			"the proxy does not say in X-Forwarded-For who connects, so its requests are refused; this is said only once")
	})
	return netip.Prefix{}, errNoAddress
}

// isListedHost says whether the request was sent to the address of a page that
// may connect. Any name can be made to point to this server.
func (server *Server) isListedHost(request *http.Request) bool {
	return slices.ContainsFunc(server.options.Origins, func(origin string) bool {
		_, host, _ := strings.Cut(origin, "://")
		return host == request.Host
	})
}
