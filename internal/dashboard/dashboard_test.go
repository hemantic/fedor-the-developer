package dashboard

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func page() fstest.MapFS {
	return fstest.MapFS{"index.html": {Data: []byte("<title>Fedor</title>")}, "app.js": {Data: []byte("let a")}, "app.css": {Data: []byte("a{}")}}
}

func ask(s *Server, method, path, host string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Host = host
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestRequests(t *testing.T) {
	t.Parallel()
	reads := 0
	s := &Server{Files: page(), Every: time.Hour, Snapshot: func() any { reads++; return reads }}
	for _, item := range []struct {
		method, path, host string
		code               int
		body               string
	}{
		{"GET", "/", "127.0.0.1:4317", 200, "Fedor"},
		{"GET", "/app.js", "localhost:4317", 200, "let a"},
		{"GET", "/app.css", "localhost", 200, "a{}"},
		{"GET", "/api/snapshot", "localhost", 200, "1"},
		{"GET", "/api/snapshot", "localhost", 200, "1"},
		{"GET", "/.gitignore", "localhost", 404, "not found"},
		{"GET", "/api/other", "localhost", 404, "not found"},
		{"POST", "/api/snapshot", "localhost", 405, "only reads"},
		{"DELETE", "/", "localhost", 405, "only reads"},
		// A foreign name that points at this address.
		{"GET", "/api/snapshot", "evil.example:4317", 403, "this machine only"},
		{"GET", "/", "", 403, "this machine only"},
	} {
		got := ask(s, item.method, item.path, item.host)
		if got.Code != item.code || !strings.Contains(got.Body.String(), item.body) {
			t.Fatalf("%v: %d %s", item, got.Code, got.Body)
		}
		for name, want := range map[string]string{"Content-Security-Policy": "default-src 'none'", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store"} {
			if !strings.Contains(got.Header().Get(name), want) {
				t.Fatalf("%v: %s is %q", item, name, got.Header().Get(name))
			}
		}
	}
	s.Files = fstest.MapFS{}
	if got := ask(s, "GET", "/", "localhost"); got.Code != 500 {
		t.Fatal(got.Code)
	}
}

func TestPolicyAllowsNothingInline(t *testing.T) {
	t.Parallel()
	if strings.Contains(policy, "unsafe") || strings.Contains(policy, "http") || strings.Contains(policy, "*") {
		t.Fatal(policy)
	}
}

func TestRunStreamsUntilTheEnd(t *testing.T) {
	t.Parallel()
	state := make(chan string, 1)
	now := "one"
	s := &Server{Files: page(), Every: 2 * time.Millisecond, Snapshot: func() any {
		select {
		case now = <-state:
		default:
		}
		return now
	}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	address, done := make(chan string, 1), make(chan error, 1)
	go func() { done <- s.Run(ctx, 0, func(url string) { address <- url }) }()
	url := <-address
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"api/stream", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()
	expect := func(want string) {
		t.Helper()
		seen, part := "", make([]byte, 256)
		for !strings.Contains(seen, want) {
			n, err := answer.Body.Read(part)
			if err != nil {
				t.Fatalf("no %q in %q: %v", want, seen, err)
			}
			seen += string(part[:n])
		}
	}
	expect("event: snapshot\ndata: \"one\"\n\n")
	expect("event: same\n")
	state <- "two"
	expect("event: snapshot\ndata: \"two\"\n\n")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, answer.Body)
}

func TestRunFailures(t *testing.T) {
	t.Parallel()
	ready := func(string) {}
	if err := (&Server{Files: fstest.MapFS{}}).Run(t.Context(), 0, ready); err == nil || !strings.Contains(err.Error(), "make build") {
		t.Fatal(err)
	}
	busy, err := net.Listen("tcp", Host+":0")
	if err != nil {
		t.Fatal(err)
	}
	address, _ := busy.Addr().(*net.TCPAddr)
	if err := (&Server{Files: page()}).Run(t.Context(), address.Port, ready); err == nil || !strings.Contains(err.Error(), "port") {
		t.Fatal(err)
	}
	_ = busy.Close()
	if err := (&Server{}).serve(t.Context(), busy); err == nil {
		t.Fatal("a closed port was served")
	}
}

type gone struct{ *httptest.ResponseRecorder }

func (gone) FlushError() error { return errors.New("gone") }

func TestStreamEndsWithTheReader(t *testing.T) {
	t.Parallel()
	s := &Server{Files: page(), Every: time.Hour, Snapshot: func() any { return 1 }}
	r := httptest.NewRequest(http.MethodGet, "/api/stream", nil)
	r.Host = "localhost"
	s.ServeHTTP(gone{httptest.NewRecorder()}, r)
}

// The build must have written the page: this is what a release ships.
func TestBuiltPage(t *testing.T) {
	t.Parallel()
	s := &Server{}
	if err := s.open(); err != nil {
		t.Fatal(err)
	}
	if got := ask(s, "GET", "/", "localhost").Body.String(); !strings.Contains(got, `src="app.js"`) {
		t.Fatal(got)
	}
}
