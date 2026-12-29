// Package dashboard serves the local page that shows the dispatchers of this
// machine. It only reads: there is no request that changes anything.
package dashboard

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

// The build writes the page here. A program that was built without it says so.
//
//go:embed all:page
var built embed.FS

// Host is the only address that the page is served on.
const Host = "127.0.0.1"

// kinds are the files of the page and their types.
var kinds = map[string]string{
	"index.html": "text/html; charset=utf-8",
	"app.js":     "text/javascript; charset=utf-8",
	"app.css":    "text/css; charset=utf-8",
}

// policy lets the page load nothing but its own files, and turns the unsafe
// ways of writing HTML off.
const policy = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src data:; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'; require-trusted-types-for 'script'; trusted-types 'none'"

// Server answers for one page.
type Server struct {
	// Snapshot reads the state. It is called only while somebody looks.
	Snapshot func() any
	// Every is the time between two readings.
	Every time.Duration
	// Files replace the built page.
	Files fs.FS

	lock sync.Mutex
	last []byte
	at   time.Time
}

// Run serves the page on this machine until ctx ends. Port 0 takes a free one,
// and ready gets the address.
func (s *Server) Run(ctx context.Context, port int, ready func(url string)) error {
	if err := s.open(); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(Host, strconv.Itoa(port)))
	if err != nil {
		return ferr.Wrap(ferr.KindConflict, "the port cannot be opened", err)
	}
	ready("http://" + listener.Addr().String() + "/")
	return s.serve(ctx, listener)
}

func (s *Server) open() error {
	if s.Files == nil {
		s.Files, _ = fs.Sub(built, "page")
	}
	for name := range kinds {
		if _, err := fs.Stat(s.Files, name); err != nil {
			return ferr.Wrap(ferr.KindNotFound, "this program was built without the dashboard page; build it with make build", err)
		}
	}
	return nil
}

func (s *Server) serve(ctx context.Context, listener net.Listener) error {
	server := &http.Server{
		Handler: s, ReadHeaderTimeout: 5 * time.Second,
		// The open streams end with ctx, so the shutdown does not wait for them.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	stop := context.AfterFunc(ctx, func() { _ = server.Shutdown(context.Background()) })
	defer stop()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return ferr.Wrap(ferr.KindIO, "serve the dashboard", err)
	}
	return nil
}

// ServeHTTP answers reading requests for this machine.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	head := w.Header()
	head.Set("Cache-Control", "no-store")
	head.Set("Content-Security-Policy", policy)
	head.Set("Cross-Origin-Resource-Policy", "same-origin")
	head.Set("Referrer-Policy", "no-referrer")
	head.Set("X-Content-Type-Options", "nosniff")
	if !local(r.Host) {
		http.Error(w, "this page is served to this machine only", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		head.Set("Allow", http.MethodGet)
		http.Error(w, "this page only reads", http.StatusMethodNotAllowed)
		return
	}
	switch r.URL.Path {
	case "/api/snapshot":
		head.Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(s.read())
	case "/api/stream":
		s.stream(w, r)
	case "/":
		s.file(w, "index.html")
	default:
		s.file(w, r.URL.Path[1:])
	}
}

// local refuses other names for this address. A foreign site could otherwise
// point its own name here and read the page from a browser.
func local(host string) bool {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return slices.Contains([]string{Host, "localhost"}, host)
}

func (s *Server) file(w http.ResponseWriter, name string) {
	kind, known := kinds[name]
	if !known {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	data, err := fs.ReadFile(s.Files, name)
	if err != nil {
		http.Error(w, "the page is missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", kind)
	_, _ = w.Write(data)
}

// read takes a new snapshot when the last one is old. All open pages share it.
func (s *Server) read() []byte {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.last == nil || time.Since(s.at) >= s.Every/2 {
		s.last, _ = json.Marshal(s.Snapshot())
		s.at = time.Now()
	}
	return s.last
}

// stream sends a snapshot when it changed, and a sign of life when it did not.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	tick := time.NewTicker(s.Every)
	defer tick.Stop()
	var sent []byte
	for {
		event, data := "same", []byte("{}")
		if next := s.read(); !bytes.Equal(next, sent) {
			event, data, sent = "snapshot", next, next
		}
		for _, part := range [][]byte{[]byte("event: " + event + "\ndata: "), data, []byte("\n\n")} {
			_, _ = w.Write(part)
		}
		if http.NewResponseController(w).Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}
