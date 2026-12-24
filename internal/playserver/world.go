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

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/limit"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	// InfoPath tells pages about this server.
	InfoPath = "/v1/info"
	// PiecesPath and the name of a piece give the piece.
	PiecesPath = "/v1/pieces/"
)

// How characters walk. Classic's speed is 6.8 tiles a second.
const (
	bodyRadius  = 0.3
	stepTiles   = 6.8 / 20
	maximumStep = 12 // height units
	thingRadius = 0.35
)

// ownID is the number of the player's own character: the first that a
// connection is told of.
const ownID = 1

// facingSouth is where a character looks at first.
const facingSouth = 128

// enter tells the browser where the player is and what is around. There is no
// game loop yet, so every character stands at the start.
func (connection *connection) enter() *ending {
	connection.entered = true
	places := connection.server.options.World
	start := places.Start()
	position := &playv1alpha1.Position{Level: start.Level, X: start.X, Y: start.Y}
	place := places.StartPlace()
	around := places.Around(start)
	chunks := make([]*playv1alpha1.Chunk, len(around))
	listed := 0
	for index, chunk := range around {
		names := make([][]byte, len(chunk.Names))
		for index := range chunk.Names {
			names[index] = chunk.Names[index][:]
		}
		listed += len(names)
		chunks[index] = &playv1alpha1.Chunk{Level: chunk.Level, X: chunk.X, Y: chunk.Y, Names: names}
	}
	for _, message := range []*playv1alpha1.ServerMessage{
		{Message: &playv1alpha1.ServerMessage_Arrived{Arrived: &playv1alpha1.Arrived{
			Arrival: 1, Plane: start.Plane, ChunkTiles: world.ChunkTiles, OwnId: ownID,
			Self: &playv1alpha1.Self{Position: position},
			Walking: &playv1alpha1.Walking{
				Radius: bodyRadius, Speed: stepTiles, MaxClimb: maximumStep, ThingRadius: uint32(walk.Units(thingRadius)),
			},
		}}},
		{Message: &playv1alpha1.ServerMessage_Pieces{Pieces: &playv1alpha1.Pieces{Chunks: chunks}}},
		{Message: &playv1alpha1.ServerMessage_Place{Place: &playv1alpha1.Place{Name: place.Name, Music: place.Music}}},
		{Message: &playv1alpha1.ServerMessage_Sight{Sight: &playv1alpha1.Sight{Things: []*playv1alpha1.Thing{
			{Id: ownID, Kind: playv1alpha1.Thing_KIND_PLAYER, Position: position, Facing: facingSouth},
		}}}},
	} {
		if end := connection.send(message); end != nil {
			return end
		}
	}
	connection.server.count("atrinik_pieces_listed_total", listed)
	return nil
}

// leaveOut answers steps without using them, as the protocol allows.
func (connection *connection) leaveOut(steps *playv1alpha1.Steps) *ending {
	connection.lastStep = max(connection.lastStep, steps.GetLast())
	start := connection.server.options.World.Start()
	return connection.send(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Positions{Positions: &playv1alpha1.Positions{
		Arrival: 1, Sights: 1,
		Self: &playv1alpha1.Self{LastStep: connection.lastStep, Position: &playv1alpha1.Position{Level: start.Level, X: start.X, Y: start.Y}},
	}}})
}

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
	case len(origins) == 0 && slices.ContainsFunc(server.options.Origins, func(origin string) bool {
		_, host, _ := strings.Cut(origin, "://")
		return host == request.Host
	}):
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
	_ = json.NewEncoder(response).Encode(struct {
		ArtRelease string `json:"art_release,omitempty"`
	}{server.options.ArtRelease})
}

func (server *Server) servePiece(response http.ResponseWriter, request *http.Request) {
	defer server.containRequest()
	result := func(result string) { server.count("atrinik_piece_requests_total", 1, "result", result) }
	remote, err := netip.ParseAddrPort(request.RemoteAddr)
	if err != nil {
		result("rejected")
		http.Error(response, "unknown address", http.StatusBadRequest)
		return
	}
	if wait, ok := server.pieceRequests.Take(limit.Address(remote.Addr()), time.Now()); !ok {
		server.limited("piece-requests")
		result("over-limit")
		response.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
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
