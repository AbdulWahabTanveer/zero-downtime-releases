package loadgen

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A backend where every fourth request fails, half the answers come from each of two releases,
// and the Host header is checked.
func backend(t *testing.T) *httptest.Server {
	t.Helper()
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "beacon.test" {
			http.Error(w, "wrong host", http.StatusMisdirectedRequest)
			return
		}
		i := n.Add(1)
		if i%2 == 0 {
			w.Header().Set("X-Beacon-Version", "2.0.0")
		} else {
			w.Header().Set("X-Beacon-Version", "1.0.0")
		}
		if i%4 == 0 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRunCountsByStatusAndVersion(t *testing.T) {
	srv := backend(t)
	o := Options{URL: srv.URL, Host: "beacon.test", RPS: 400, Requests: 40, Concurrency: 1, MaxErrorRatio: -1}
	s, err := Run(context.Background(), srv.Client(), o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Requests != 40 || s.Failed != 10 || s.Statuses["200"] != 30 || s.Statuses["500"] != 10 {
		t.Fatalf("unexpected totals %+v", s)
	}
	if s.Versions["1.0.0"] != 20 || s.Versions["2.0.0"] != 20 || s.FailuresByVersion["2.0.0"] != 10 {
		t.Fatalf("unexpected versions %+v / %+v", s.Versions, s.FailuresByVersion)
	}
	if s.ErrorRatio != 0.25 || s.FirstFailureAfterS == nil {
		t.Fatalf("error ratio %v, first failure %v", s.ErrorRatio, s.FirstFailureAfterS)
	}
}

func TestCheck(t *testing.T) {
	s := Summary{Requests: 100, Failed: 2, ErrorRatio: 0.02, P95Ms: 120}
	if err := s.Check(Options{MaxErrorRatio: 0.05, MaxP95: 200 * time.Millisecond}); err != nil {
		t.Fatalf("should pass: %v", err)
	}
	err := s.Check(Options{MaxErrorRatio: 0, MaxP95: 100 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "error ratio") || !strings.Contains(err.Error(), "p95") {
		t.Fatalf("should report both thresholds: %v", err)
	}
	if err := (Summary{}).Check(Options{MaxErrorRatio: -1}); err == nil {
		t.Fatal("a run that sent nothing must not pass")
	}
}

func TestTransportErrorsAreFailures(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens any more
	s, _ := Run(context.Background(), http.DefaultClient, Options{URL: url, RPS: 200, Requests: 5, MaxErrorRatio: -1})
	if s.Requests != 5 || s.Failed != 5 || s.Statuses["error"] != 5 {
		t.Fatalf("unexpected %+v", s)
	}
}

func TestStopsOnCancelAndLetsRequestsFinish(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.Header().Set("X-Beacon-Version", "1.0.0")
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	s, _ := Run(ctx, srv.Client(), Options{URL: srv.URL, RPS: 50, MaxErrorRatio: -1})
	if s.Requests == 0 || s.Failed != 0 {
		t.Fatalf("requests in flight at stop must complete, not fail: %+v", s)
	}
}

func TestWaitReady(t *testing.T) {
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	o := Options{URL: srv.URL}
	if err := WaitReady(context.Background(), srv.Client(), o, 700*time.Millisecond); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("a target that never comes up must time out with its last status, got %v", err)
	}
	time.AfterFunc(300*time.Millisecond, func() { up.Store(true) })
	if err := WaitReady(context.Background(), srv.Client(), o, 3*time.Second); err != nil {
		t.Fatalf("should return once the target answers: %v", err)
	}
}

func TestQuantiles(t *testing.T) {
	var l latencies
	for ms := 1; ms <= 100; ms++ {
		l.add(time.Duration(ms) * time.Millisecond)
	}
	if p50, p95 := l.quantile(0.5, 100), l.quantile(0.95, 100); p50 != 50 || p95 != 95 {
		t.Fatalf("p50 %v p95 %v", p50, p95)
	}
	l.add(time.Hour)
	if got := l.quantile(1, 101); got != 10000 {
		t.Fatalf("overflow bucket %v", got)
	}
}
