package playserver

import (
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/world"
)

const (
	// InfoPath tells pages about this server.
	InfoPath = "/v1/info"
	// PiecesPath and the name of a piece give the piece.
	PiecesPath = "/v1/pieces/"
)

// allowPage lets only the listed pages read an answer. A browser does not name
// the page if it has the same address as the request. Then that address must be
// a listed one, as any name can be made to point to this computer.
func (server *Server) allowPage(response http.ResponseWriter, request *http.Request) bool {
	response.Header().Set("Vary", "Origin, Accept-Encoding")
	response.Header().Set("X-Content-Type-Options", "nosniff")
	if request.Method != http.MethodGet {
		response.Header().Set("Allow", http.MethodGet)
		http.Error(response, "only GET is possible", http.StatusMethodNotAllowed)
		return false
	}
	switch origins := request.Header.Values("Origin"); {
	case len(origins) == 0 && server.isListedHost(request):
	case len(origins) == 1 && slices.Contains(server.options.Origins, origins[0]):
		response.Header().Set("Access-Control-Allow-Origin", origins[0])
		response.Header().Set("Access-Control-Expose-Headers", "Retry-After")
	default:
		http.Error(response, "this page may not connect", http.StatusForbidden)
		return false
	}
	return true
}

func (server *Server) serveInfo(response http.ResponseWriter, request *http.Request) {
	defer server.containRequest()
	if !server.allowPage(response, request) {
		return
	}
	response.Header().Set("Content-Type", "application/json")
	response.Header().Set("Cache-Control", "no-store")
	info := info{ArtRelease: server.options.ArtRelease}
	if offered := server.options.WebTransport; offered != nil {
		info.WebTransport = &webTransportInfo{}
		if offered.Fingerprints != nil {
			for _, fingerprint := range offered.Fingerprints() {
				info.WebTransport.CertificateSHA256 = append(info.WebTransport.CertificateSHA256, hex.EncodeToString(fingerprint[:]))
			}
		}
	}
	_ = json.NewEncoder(response).Encode(info)
}

// info is the answer at InfoPath.
type info struct {
	ArtRelease string `json:"art_release,omitempty"`
	// WebTransport is there if the server offers it, at Path of its own address
	// with https. A WebSocket is always offered.
	WebTransport *webTransportInfo `json:"webtransport,omitempty"`
}

type webTransportInfo struct {
	// CertificateSHA256 are the fingerprints that the page must give to the
	// browser, in hex. Without them the browser trusts the certificate anyway.
	CertificateSHA256 []string `json:"certificate_sha256,omitempty"`
}

// countRequest counts a request for a piece or a file of the page. It returns
// whose it is, and the status to refuse it with, or 200.
func (server *Server) countRequest(response http.ResponseWriter, request *http.Request) (netip.Prefix, int) {
	source, err := server.source(request)
	if err != nil {
		return source, http.StatusBadRequest
	}
	if wait, ok := server.pieceRequests.Take(source, time.Now()); !ok {
		server.limited("piece-requests")
		response.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		return source, http.StatusTooManyRequests
	}
	return source, http.StatusOK
}

func (server *Server) servePiece(response http.ResponseWriter, request *http.Request) {
	defer server.containRequest()
	result := func(result string) { server.count("atrinik_piece_requests_total", 1, "result", result) }
	switch _, status := server.countRequest(response, request); status {
	case http.StatusBadRequest:
		result("rejected")
		http.Error(response, "unknown address", http.StatusBadRequest)
		return
	case http.StatusTooManyRequests:
		result("over-limit")
		// A page may only see why if it may read the answer.
		if server.allowPage(response, request) {
			http.Error(response, "too many requests", http.StatusTooManyRequests)
		}
		return
	}
	if !server.allowPage(response, request) {
		result("rejected")
		return
	}
	piece, found := server.findPiece(strings.TrimPrefix(request.URL.Path, PiecesPath))
	if !found {
		result("not-found")
		response.Header().Set("Cache-Control", "no-store")
		http.Error(response, "there is no such piece", http.StatusNotFound)
		return
	}
	data, header := piece.Plain, response.Header()
	if acceptsGzip(request.Header.Get("Accept-Encoding")) {
		data = piece.Gzip
		header.Set("Content-Encoding", "gzip")
	}
	header.Set("Content-Type", "application/octet-stream")
	// The name is that of the content, so the answer never changes.
	header.Set("Cache-Control", "public, max-age=31536000, immutable")
	header.Set("Content-Length", strconv.Itoa(len(data)))
	written, _ := response.Write(data)
	result("accepted")
	server.count("atrinik_piece_bytes_total", written)
}

// findPiece accepts a name only as it is written in the protocol, so that a
// piece has one address.
func (server *Server) findPiece(text string) (world.Piece, bool) {
	var name world.Name
	if len(text) != hex.EncodedLen(play.PieceNameBytes) || strings.ToLower(text) != text {
		return world.Piece{}, false
	}
	if _, err := hex.Decode(name[:], []byte(text)); err != nil {
		return world.Piece{}, false
	}
	return server.options.World.Piece(name)
}

// acceptsGzip reads the form that browsers send. Whoever weighs encodings gets
// the plain data unless gzip stands there without a weight.
func acceptsGzip(accepted string) bool {
	for encoding := range strings.SplitSeq(accepted, ",") {
		if strings.EqualFold(strings.TrimSpace(encoding), "gzip") {
			return true
		}
	}
	return false
}
