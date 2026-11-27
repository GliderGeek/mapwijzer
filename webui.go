// Browser UI: a small HTTP server on 127.0.0.1 serves web/index.html and a
// JSON API; the default browser is opened on it. The process exits when the
// page has been gone for a while (or a newer launch replaces it).
package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed web/index.html
var indexHTML []byte

const (
	pingTimeout  = 3 * time.Minute  // page gone (browsers throttle background tabs, so be generous)
	startTimeout = 2 * time.Minute  // browser never opened the page
	byeGrace     = 10 * time.Second // after the tab closes, wait for a possible reload
)

// ---------------------------------------------------------------- settings

type settings struct {
	Root        string   `json:"root"`
	Patterns    []string `json:"patterns"`
	OutName     string   `json:"outName"`
	SingleSheet bool     `json:"singleSheet"`
}

func settingsPath() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "Mapwijzer", "settings.json")
}

func loadSettings() settings {
	s := settings{Patterns: append([]string{}, defaultSkips...), OutName: defaultOutName}
	if p := settingsPath(); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			_ = json.Unmarshal(b, &s)
		}
	}
	if s.Patterns == nil {
		s.Patterns = []string{}
	}
	return s
}

func saveSettings(s settings) {
	p := settingsPath()
	if p == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	b, _ := json.MarshalIndent(s, "", "  ")
	_ = os.WriteFile(p, b, 0o644)
}

// ---------------------------------------------------------------- server

type job struct {
	Running  bool   `json:"running"`
	Done     bool   `json:"done"`
	Message  string `json:"message"`
	Error    string `json:"error,omitempty"`
	Summary  string `json:"summary,omitempty"`
	Warnings int    `json:"warnings"`
	OutName  string `json:"outName,omitempty"`
	out      string
}

type server struct {
	token    string
	quit     chan struct{}
	quitOnce sync.Once

	mu       sync.Mutex
	settings settings
	job      job
	lastPing time.Time
	byeAt    time.Time
}

func runGUI() {
	if detachFromLauncher() {
		return
	}
	// Already running? Then just show that page again.
	if url := runningInstance(); url != "" {
		openBrowser(url)
		return
	}

	tok := make([]byte, 16)
	_, _ = rand.Read(tok)
	s := &server{token: hex.EncodeToString(tok), quit: make(chan struct{}), settings: loadSettings()}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, "FOUT:", err)
		os.Exit(1)
	}
	url := fmt.Sprintf("http://%s/?t=%s", ln.Addr(), s.token)
	writeInstance(url)
	defer removeInstance(url)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(indexHTML)
	})
	mux.HandleFunc("/icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(iconPNG)
	})
	s.api(mux, "/api/state", s.handleState)
	s.api(mux, "/api/settings", s.handleSettings)
	s.api(mux, "/api/archives", s.handleArchives)
	s.api(mux, "/api/pick", s.handlePick)
	s.api(mux, "/api/run", s.handleRun)
	s.api(mux, "/api/status", s.handleStatus)
	s.api(mux, "/api/open", func(*http.Request) (any, error) { return nil, openFile(s.outPath()) })
	s.api(mux, "/api/reveal", func(*http.Request) (any, error) { return nil, revealFile(s.outPath()) })
	s.api(mux, "/api/ping", s.handlePing)
	s.api(mux, "/api/bye", s.handleBye)
	s.api(mux, "/api/quit", func(*http.Request) (any, error) {
		go func() { time.Sleep(300 * time.Millisecond); s.quitOnce.Do(func() { close(s.quit) }) }()
		return nil, nil
	})

	go http.Serve(ln, mux)
	fmt.Println("Mapwijzer draait op", url)
	fmt.Println("Sluit dit venster of het browsertabblad om te stoppen.")
	openBrowser(url)
	s.watchdog()
}

// ---------------------------------------------------------------- single instance

func instancePath() string {
	p := settingsPath()
	if p == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(p), "instance.txt")
}

// selfID identifies this exact program file, so a different copy or a
// newer build is not mistaken for "the same Mapwijzer".
func selfID() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	fi, err := os.Stat(exe)
	if err != nil {
		return exe
	}
	return fmt.Sprintf("%s|%d|%d", exe, fi.Size(), fi.ModTime().UnixNano())
}

// postInstance calls an API endpoint of another running instance.
func postInstance(url, path string) bool {
	i := strings.Index(url, "/?t=")
	if i < 0 {
		return false
	}
	req, err := http.NewRequest(http.MethodPost, url[:i]+path, strings.NewReader("{}"))
	if err != nil {
		return false
	}
	req.Header.Set("X-Token", url[i+len("/?t="):])
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// runningInstance returns the page URL of this same Mapwijzer if it is
// already running. A different copy or version that is running is asked to
// stop, so the one the user just started takes over.
func runningInstance() string {
	p := instancePath()
	if p == "" {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	lines := strings.SplitN(strings.TrimSpace(string(b)), "\n", 2)
	url, id := lines[0], ""
	if len(lines) == 2 {
		id = strings.TrimSpace(lines[1])
	}
	if !postInstance(url, "/api/ping") {
		return ""
	}
	if id != "" && id == selfID() {
		return url
	}
	postInstance(url, "/api/quit")
	for i := 0; i < 20 && postInstance(url, "/api/ping"); i++ {
		time.Sleep(150 * time.Millisecond)
	}
	return ""
}

func writeInstance(url string) {
	if p := instancePath(); p != "" {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(url+"\n"+selfID()+"\n"), 0o600)
	}
}

func removeInstance(url string) {
	p := instancePath()
	if b, err := os.ReadFile(p); err == nil && strings.SplitN(string(b), "\n", 2)[0] == url {
		_ = os.Remove(p)
	}
}

func openBrowser(url string) {
	if os.Getenv("MAPWIJZER_NO_BROWSER") != "" { // for testing
		return
	}
	if err := openFile(url); err != nil {
		fmt.Fprintln(os.Stderr, "Kon de browser niet openen; open zelf:", url)
	}
}

// watchdog blocks until the program should exit.
func (s *server) watchdog() {
	started := time.Now()
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.quit:
			return
		case <-t.C:
		}
		s.mu.Lock()
		running, last, bye := s.job.Running, s.lastPing, s.byeAt
		s.mu.Unlock()
		if running {
			continue
		}
		now := time.Now()
		switch {
		case last.IsZero() && now.Sub(started) > startTimeout,
			!last.IsZero() && now.Sub(last) > pingTimeout,
			!bye.IsZero() && last.Before(bye) && now.Sub(bye) > byeGrace:
			return
		}
	}
}

// api registers a JSON endpoint protected by the session token. The token
// keeps other web pages in the browser from talking to this local server.
func (s *server) api(mux *http.ServeMux, path string, fn func(*http.Request) (any, error)) {
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("X-Token")
		if tok == "" {
			tok = r.URL.Query().Get("t") // sendBeacon cannot set headers
		}
		if tok != s.token || r.Method != http.MethodPost {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		res, err := fn(r)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		if res == nil {
			res = map[string]any{}
		}
		json.NewEncoder(w).Encode(res)
	})
}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return fmt.Errorf("ongeldig verzoek: %w", err)
	}
	return nil
}

func (s *server) outPath() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.job.out
}

func (s *server) handleState(*http.Request) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{"settings": s.settings, "defaults": defaultSkips, "job": s.job}, nil
}

func (s *server) handleSettings(r *http.Request) (any, error) {
	var in settings
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.settings = in
	s.mu.Unlock()
	saveSettings(in)
	return nil, nil
}

func (s *server) handleArchives(r *http.Request) (any, error) {
	var in settings
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	root := strings.TrimSpace(in.Root)
	if root == "" {
		return map[string]any{"message": "Nog geen map gekozen."}, nil
	}
	root = filepath.Clean(root)
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return map[string]any{"warn": true, "message": "Deze map bestaat niet."}, nil
	}
	skip, err := newSkipper(in.Patterns)
	if err != nil {
		return nil, err
	}
	names, err := listArchives(root, skip)
	if err != nil {
		return map[string]any{"warn": true, "message": "Kan de map niet lezen: " + err.Error()}, nil
	}
	loose, err := listLooseFiles(root, skip)
	if err != nil {
		return map[string]any{"warn": true, "message": "Kan de map niet lezen: " + err.Error()}, nil
	}
	loose = withoutOutput(loose, root, filepath.Join(root, normalizeOutName(in.OutName)))
	if len(names) == 0 && len(loose) == 0 {
		return map[string]any{"warn": true, "message": "Deze map is leeg (of alles wordt overgeslagen)."}, nil
	}
	if names == nil {
		names = []string{}
	}
	return map[string]any{
		"archives":   names,
		"looseFiles": len(loose),
		"looseSheet": looseSheetName,
		"rootName":   singleSheetName(root),
	}, nil
}

func (s *server) handlePick(*http.Request) (any, error) {
	p, err := pickFolderDialog()
	switch {
	case err == nil:
		return map[string]any{"root": filepath.Clean(p)}, nil
	case errors.Is(err, errCancelled):
		return map[string]any{"cancelled": true}, nil
	default:
		return map[string]any{"unavailable": true}, nil
	}
}

func (s *server) handleRun(r *http.Request) (any, error) {
	var in struct {
		settings
		Overwrite bool `json:"overwrite"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	root := filepath.Clean(strings.TrimSpace(in.Root))
	if fi, err := os.Stat(root); in.Root == "" || err != nil || !fi.IsDir() {
		return nil, errors.New("kies eerst de map met de archieven (stap 1)")
	}
	skip, err := newSkipper(in.Patterns)
	if err != nil {
		return nil, err
	}
	name := normalizeOutName(in.OutName)
	out := filepath.Join(root, name)
	if _, err := os.Stat(out); err == nil && !in.Overwrite {
		return map[string]any{"exists": true, "outName": name}, nil
	}

	s.mu.Lock()
	if s.job.Running {
		s.mu.Unlock()
		return nil, errors.New("er loopt al een opdracht")
	}
	s.settings = settings{Root: root, Patterns: in.Patterns, OutName: name, SingleSheet: in.SingleSheet}
	s.job = job{Running: true, Message: "Bezig…", OutName: name, out: out}
	s.mu.Unlock()
	saveSettings(s.settings)

	go func() {
		res, err := Generate(root, skip, out, in.SingleSheet, func(msg string) {
			s.mu.Lock()
			s.job.Message = msg
			s.mu.Unlock()
		})
		s.mu.Lock()
		defer s.mu.Unlock()
		s.job.Running, s.job.Done = false, true
		if err != nil {
			s.job.Error = err.Error()
			s.job.Message = "Mislukt."
			return
		}
		s.job.Message = ""
		s.job.Summary = fmt.Sprintf("Klaar: %d %s, %d bestanden, %d overgeslagen. Opgeslagen als %s.",
			res.Sheets, plural(res.Sheets, "tabblad", "tabbladen"), res.Files, res.Skipped, name)
		s.job.Warnings = len(res.Warnings)
	}()
	return map[string]any{"started": true}, nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (s *server) handleStatus(*http.Request) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.job, nil
}

func (s *server) handlePing(*http.Request) (any, error) {
	s.mu.Lock()
	s.lastPing = time.Now()
	s.mu.Unlock()
	return nil, nil
}

func (s *server) handleBye(*http.Request) (any, error) {
	s.mu.Lock()
	s.byeAt = time.Now()
	s.mu.Unlock()
	return nil, nil
}
