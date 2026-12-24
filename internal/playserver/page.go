package playserver

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
)

const pageStart = "index.html"

// pagePolicy lets the page load and reach only what is at its own address.
const pagePolicy = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; connect-src 'self'; media-src 'self' blob:; object-src 'none'; base-uri 'none'; " +
	"form-action 'self'; frame-ancestors 'none'"

// pageTypes are not taken from the computer, where other programs can change them.
var pageTypes = map[string]string{
	".css":   "text/css; charset=utf-8",
	".html":  "text/html; charset=utf-8",
	".ico":   "image/x-icon",
	".jpg":   "image/jpeg",
	".js":    "text/javascript; charset=utf-8",
	".json":  "application/json",
	".mjs":   "text/javascript; charset=utf-8",
	".mp3":   "audio/mpeg",
	".ogg":   "audio/ogg",
	".png":   "image/png",
	".svg":   "image/svg+xml",
	".txt":   "text/plain; charset=utf-8",
	".wasm":  "application/wasm",
	".webp":  "image/webp",
	".woff2": "font/woff2",
}

// CheckPage says whether the folder has a page.
func CheckPage(folder string) error {
	file, _, err := openPageFile(folder, pageStart)
	if err != nil {
		return errors.New("the page's folder cannot be used, or has no index.html")
	}
	return file.Close()
}

// servePage gives out the files of one folder, and nothing else. They are
// public, but only useful at an address whose page may connect.
func (server *Server) servePage(response http.ResponseWriter, request *http.Request) {
	defer server.containRequest()
	header := response.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		header.Set("Allow", "GET, HEAD")
		http.Error(response, "only GET is possible", http.StatusMethodNotAllowed)
		return
	}
	source, status := server.countRequest(response, request)
	switch status {
	case http.StatusBadRequest:
		http.Error(response, "unknown address", status)
		return
	case http.StatusTooManyRequests:
		http.Error(response, "too many requests", status)
		return
	}
	if !server.isListedHost(request) {
		http.Error(response, "the server has no page at this address; its operator can allow it", http.StatusForbidden)
		return
	}
	if inAll, forSource := server.downloads.Enter(source); !inAll || !forSource {
		server.limited("page-downloads")
		header.Set("Retry-After", "1")
		http.Error(response, "too many downloads at once", http.StatusTooManyRequests)
		return
	}
	defer server.downloads.Leave(source)
	name := strings.TrimPrefix(request.URL.Path, "/")
	if name == "" {
		name = pageStart
	}
	file, about, err := openPageFile(server.options.Page, name)
	if err != nil {
		header.Set("Cache-Control", "no-store")
		http.NotFound(response, request)
		return
	}
	defer file.Close()
	kind := pageTypes[path.Ext(name)]
	if kind == "" {
		kind = "application/octet-stream"
	}
	header.Set("Content-Type", kind)
	header.Set("Content-Security-Policy", pagePolicy)
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	changed := about.ModTime()
	switch {
	case strings.HasPrefix(name, "assets/"):
		// The web client's build names these after their content.
		header.Set("Cache-Control", "public, max-age=31536000, immutable")
	case name == pageStart:
		// It names the others, so an old one must never pass as unchanged. Some
		// tools give all files the same time.
		header.Set("Cache-Control", "no-store")
		changed = time.Time{}
	default:
		header.Set("Cache-Control", "no-cache")
	}
	http.ServeContent(&patientWriter{response, http.NewResponseController(response), server.options.Limits.Write}, request, name, changed, file)
}

// openPageFile opens an ordinary file inside the folder. Links may not lead out
// of it. The folder is opened each time, so that it can be replaced.
func openPageFile(folder, name string) (*os.File, fs.FileInfo, error) {
	// Hidden files, such as .git, are there by mistake. Windows gives the other
	// characters a meaning: GIT~1 can be another name for .git.
	if !fs.ValidPath(name) || strings.HasPrefix(name, ".") || strings.Contains(name, "/.") || strings.ContainsAny(name, "\\:~\x00") {
		return nil, nil, fs.ErrNotExist
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	about, err := root.Stat(name) // First, because opening a pipe would wait.
	if err != nil {
		return nil, nil, err
	}
	if !about.Mode().IsRegular() {
		return nil, nil, fs.ErrNotExist
	}
	file, err := root.Open(name)
	return file, about, err
}

// patientWriter sends large files to slow browsers: the time to write counts
// for each part, not for the whole.
type patientWriter struct {
	http.ResponseWriter
	control  *http.ResponseController
	patience time.Duration
}

func (writer *patientWriter) Write(data []byte) (int, error) {
	const part = 32 << 10
	written := 0
	for {
		if err := writer.control.SetWriteDeadline(time.Now().Add(writer.patience)); err != nil {
			return written, err
		}
		count, err := writer.ResponseWriter.Write(data[:min(part, len(data))])
		written += count
		data = data[count:]
		if err != nil || len(data) == 0 {
			return written, err
		}
	}
}
