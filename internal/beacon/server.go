package beacon

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

//go:embed web
var webFS embed.FS

var page = template.Must(template.ParseFS(webFS, "web/index.html"))

// Server holds the handlers and the readiness state.
type Server struct {
	cfg      Config
	log      *slog.Logger
	registry *prometheus.Registry
	draining atomic.Bool

	// Replaced in tests so faults are deterministic and latency costs no wall time.
	random func() float64
	sleep  func(context.Context, time.Duration) error
}

// New builds a Server with its own metrics registry.
func New(cfg Config, log *slog.Logger) *Server {
	s := &Server{
		cfg:      cfg,
		log:      log,
		registry: prometheus.NewRegistry(),
		random:   rand.Float64,
		sleep:    sleepCtx,
	}
	s.registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return s
}

// Handler returns the routes. Only user routes are instrumented and subject to faults: probes
// and scrapes are not user traffic, and counting them would dilute the error ratio the
// release analysis reads.
func (s *Server) Handler() http.Handler {
	// Every series carries the version, so dashboards and queries can split by release
	// without joining on pod labels.
	reg := prometheus.WrapRegistererWith(prometheus.Labels{"version": s.cfg.Version}, s.registry)
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "User requests by route, method and status code.",
	}, []string{"route", "method", "code"})
	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "http_request_duration_seconds",
		Help: "User request latency by route and method.",
		// The release analysis checks p95 against 0.3s, so 0.3 is a bucket boundary.
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.2, 0.3, 0.5, 1, 2.5},
	}, []string{"route", "method"})
	build := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "beacon_build_info",
		Help: "Always 1. Labels carry the running release.",
	}, []string{"commit", "color"})
	reg.MustRegister(requests, duration, build)
	build.WithLabelValues(s.cfg.Commit, s.cfg.Color).Set(1)

	instrument := func(route string, h http.Handler) http.Handler {
		// Create the success and error series up front. A series that only appears on the first
		// error has no rate until a second sample exists, so the first failures would go unseen.
		for _, code := range []string{"200", "500"} {
			requests.WithLabelValues(route, "get", code)
		}
		duration.WithLabelValues(route, "get")
		labels := prometheus.Labels{"route": route}
		return promhttp.InstrumentHandlerDuration(duration.MustCurryWith(labels),
			promhttp.InstrumentHandlerCounter(requests.MustCurryWith(labels), h))
	}

	static, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	mux.Handle("GET /{$}", instrument("home", s.faulty(http.HandlerFunc(s.home))))
	mux.Handle("GET /api/version", instrument("version", s.faulty(http.HandlerFunc(s.version))))
	mux.Handle("GET /static/", instrument("static", http.StripPrefix("/static/", http.FileServerFS(static))))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { text(w, http.StatusOK, "ok") })
	mux.HandleFunc("GET /readyz", s.ready)
	mux.Handle("GET /metrics", promhttp.HandlerFor(s.registry, promhttp.HandlerOpts{}))
	return headers(s.cfg.Version, mux)
}

// Drain makes readiness fail, so the pod is taken out of Service endpoints while it keeps serving.
func (s *Server) Drain() { s.draining.Store(true) }

func (s *Server) ready(w http.ResponseWriter, _ *http.Request) {
	if s.draining.Load() {
		text(w, http.StatusServiceUnavailable, "draining")
		return
	}
	text(w, http.StatusOK, "ready")
}

type versionInfo struct {
	Version string `json:"version"`
	Color   string `json:"color"`
	Hex     string `json:"hex"`
	Commit  string `json:"commit"`
	Pod     string `json:"pod"`
}

func (s *Server) info() versionInfo {
	return versionInfo{Version: s.cfg.Version, Color: s.cfg.Color, Hex: colors[s.cfg.Color], Commit: s.cfg.Commit, Pod: s.cfg.Pod}
}

func (s *Server) version(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.info())
}

func (s *Server) home(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := page.Execute(w, s.info()); err != nil {
		s.log.Error("render page", "err", err)
	}
}

// faulty applies the configured latency and error rate to a user route.
func (s *Server) faulty(next http.Handler) http.Handler {
	if s.cfg.FaultErrorRate == 0 && s.cfg.FaultLatency == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.FaultLatency > 0 {
			if err := s.sleep(r.Context(), s.cfg.FaultLatency); err != nil {
				return // client went away
			}
		}
		if s.random() < s.cfg.FaultErrorRate {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"injected fault"}` + "\n"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func headers(version string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Beacon-Version", version)
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		next.ServeHTTP(w, r)
	})
}

func text(w http.ResponseWriter, code int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(body + "\n"))
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Serve runs the HTTP server on ln until ctx is cancelled (SIGTERM in production), then shuts
// down without dropping requests:
//
//  1. readiness fails, so the endpoint controller and the ingress stop sending new requests;
//  2. after ShutdownDelay it stops accepting connections and lets in-flight requests finish,
//     closing idle keep-alive connections, for at most ShutdownTimeout.
//
// On Kubernetes the preStop hook runs before SIGTERM arrives, so by step 1 the pod has
// usually already left the endpoints.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		// Longer than the proxy's idle timeout (Traefik: 90s), so the proxy closes idle
		// connections first and never reuses one this server has just closed.
		IdleTimeout: 120 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	s.log.Info("listening", "addr", ln.Addr().String(), "version", s.cfg.Version, "color", s.cfg.Color,
		"fault_error_rate", s.cfg.FaultErrorRate, "fault_latency", s.cfg.FaultLatency.String())

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	s.Drain()
	s.log.Info("draining", "delay", s.cfg.ShutdownDelay.String(), "timeout", s.cfg.ShutdownTimeout.String())
	time.Sleep(s.cfg.ShutdownDelay)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	s.log.Info("stopped")
	return nil
}
