package beacon

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testConfig() Config {
	return Config{Port: "0", Version: "2.0.0", Commit: "abc1234", Color: "green", Pod: "beacon-7d9f-x", ShutdownTimeout: 5 * time.Second}
}

func newTestServer(cfg Config) *Server {
	s := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.sleep = func(context.Context, time.Duration) error { return nil }
	return s
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestConfigFromEnv(t *testing.T) {
	env := map[string]string{"APP_VERSION": "1.2.3", "APP_COLOR": "purple", "FAULT_ERROR_RATE": "0.25", "FAULT_LATENCY": "150ms"}
	cfg, err := ConfigFromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version != "1.2.3" || cfg.Color != "purple" || cfg.FaultErrorRate != 0.25 || cfg.FaultLatency != 150*time.Millisecond || cfg.Port != "8080" {
		t.Fatalf("unexpected config %+v", cfg)
	}

	for name, bad := range map[string]map[string]string{
		"error rate above 1": {"FAULT_ERROR_RATE": "1.5"},
		"error rate text":    {"FAULT_ERROR_RATE": "lots"},
		"latency no unit":    {"FAULT_LATENCY": "300"},
		"unknown colour":     {"APP_COLOR": "url(evil)"},
	} {
		if _, err := ConfigFromEnv(func(k string) string { return bad[k] }); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestVersionAndPage(t *testing.T) {
	h := newTestServer(testConfig()).Handler()

	rec := get(t, h, "/api/version")
	if rec.Code != http.StatusOK || rec.Header().Get("X-Beacon-Version") != "2.0.0" {
		t.Fatalf("version: %d %v", rec.Code, rec.Header())
	}
	var body versionInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Version != "2.0.0" || body.Hex != colors["green"] || body.Pod != "beacon-7d9f-x" {
		t.Fatalf("version body %q: %v", rec.Body.String(), err)
	}

	rec = get(t, h, "/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "2.0.0") || !strings.Contains(rec.Body.String(), `data-hex="#16a34a"`) {
		t.Fatalf("page: %d %s", rec.Code, rec.Body.String())
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("page has no CSP: %q", csp)
	}
	if rec := get(t, h, "/static/app.js"); rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("static: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec := get(t, h, "/nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route: %d", rec.Code)
	}
}

func TestProbesAndDrain(t *testing.T) {
	s := newTestServer(testConfig())
	h := s.Handler()
	if get(t, h, "/healthz").Code != http.StatusOK || get(t, h, "/readyz").Code != http.StatusOK {
		t.Fatal("probes should pass on a fresh server")
	}
	s.Drain()
	if got := get(t, h, "/readyz").Code; got != http.StatusServiceUnavailable {
		t.Fatalf("readiness while draining: %d", got)
	}
	if get(t, h, "/healthz").Code != http.StatusOK || get(t, h, "/api/version").Code != http.StatusOK {
		t.Fatal("a draining server must stay alive and keep serving")
	}
}

func TestFaultsHitUserRoutesOnly(t *testing.T) {
	cfg := testConfig()
	cfg.FaultErrorRate = 1
	cfg.FaultLatency = 400 * time.Millisecond
	s := newTestServer(cfg)
	var slept time.Duration
	s.sleep = func(_ context.Context, d time.Duration) error { slept += d; return nil }
	h := s.Handler()

	if got := get(t, h, "/api/version").Code; got != http.StatusInternalServerError {
		t.Fatalf("faulty version route: %d", got)
	}
	if got := get(t, h, "/").Code; got != http.StatusInternalServerError {
		t.Fatalf("faulty page: %d", got)
	}
	if slept != 800*time.Millisecond {
		t.Fatalf("latency injected %s, want 800ms over two requests", slept)
	}
	for _, path := range []string{"/healthz", "/readyz", "/metrics", "/static/style.css"} {
		if got := get(t, h, path).Code; got != http.StatusOK {
			t.Errorf("%s must not be affected by faults, got %d", path, got)
		}
	}
}

func TestFaultRateIsAShare(t *testing.T) {
	cfg := testConfig()
	cfg.FaultErrorRate = 0.3
	s := newTestServer(cfg)
	draws := []float64{0.1, 0.5, 0.29, 0.31, 0.9}
	s.random = func() float64 { v := draws[0]; draws = draws[1:]; return v }
	h := s.Handler()
	var failed int
	for range 5 {
		if get(t, h, "/api/version").Code == http.StatusInternalServerError {
			failed++
		}
	}
	if failed != 2 {
		t.Fatalf("%d of 5 failed, want 2 (draws below 0.3)", failed)
	}
}

func TestMetrics(t *testing.T) {
	cfg := testConfig()
	cfg.FaultErrorRate = 1
	h := newTestServer(cfg).Handler()
	get(t, h, "/api/version")
	get(t, h, "/healthz")

	body := get(t, h, "/metrics").Body.String()
	for _, want := range []string{
		`http_requests_total{code="500",method="get",route="version",version="2.0.0"} 1`,
		// Pre-created, so the success series exists before the first success.
		`http_requests_total{code="200",method="get",route="version",version="2.0.0"} 0`,
		`http_request_duration_seconds_bucket{method="get",route="version",version="2.0.0",le="0.3"}`,
		`beacon_build_info{color="green",commit="abc1234",version="2.0.0"} 1`,
		`go_goroutines`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %s", want)
		}
	}
	if strings.Contains(body, `route="healthz"`) {
		t.Error("probes must not be counted as user traffic")
	}
}

// Shutting down must not fail a request that is already being served, and readiness must flip first.
func TestServeDrainsInFlightRequests(t *testing.T) {
	cfg := testConfig()
	cfg.FaultLatency = 300 * time.Millisecond // a slow request that is in flight when SIGTERM arrives
	s := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()
	base := "http://" + ln.Addr().String()

	result := make(chan int, 1)
	go func() {
		res, err := http.Get(base + "/api/version")
		if err != nil {
			result <- 0
			return
		}
		_ = res.Body.Close()
		result <- res.StatusCode
	}()
	time.Sleep(100 * time.Millisecond) // the request is now inside the handler
	cancel()

	if code := <-result; code != http.StatusOK {
		t.Fatalf("in-flight request got %d during shutdown", code)
	}
	if err := <-done; err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if !s.draining.Load() {
		t.Fatal("readiness should fail once shutdown starts")
	}
	if _, err := http.Get(base + "/healthz"); err == nil {
		t.Fatal("server should refuse connections after shutdown")
	}
}
