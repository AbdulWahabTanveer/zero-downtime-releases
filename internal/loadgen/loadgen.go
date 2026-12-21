// Package loadgen sends a steady stream of GET requests and counts what came back, by status
// and by the release that answered (the X-Beacon-Version header). It is the client side of
// the end-to-end test, the blue-green smoke check, and the synthetic traffic on the live demo.
package loadgen

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Options controls one run. Zero Duration and zero Requests mean "until ctx is cancelled".
type Options struct {
	URL         string
	Host        string // sent as the Host header, to reach a virtual host through an ingress
	RPS         float64
	Duration    time.Duration
	Requests    int64
	Timeout     time.Duration // per request
	Concurrency int           // requests in flight at most; a tick with no free slot is counted as dropped

	MaxErrorRatio float64       // fail Check when the error ratio is above this; negative disables
	MaxP95        time.Duration // fail Check when p95 latency is above this; zero disables

	ReportEvery time.Duration // call Report with the running totals this often; zero disables
	Report      func(Summary)
}

// Summary is what a run produced. A request fails when it gets no response or a status other than 2xx.
type Summary struct {
	Requests           int64            `json:"requests"`
	Failed             int64            `json:"failed"`
	Dropped            int64            `json:"dropped"`
	ErrorRatio         float64          `json:"error_ratio"`
	Statuses           map[string]int64 `json:"statuses"`
	Versions           map[string]int64 `json:"versions"`
	FailuresByVersion  map[string]int64 `json:"failures_by_version"`
	P50Ms              float64          `json:"p50_ms"`
	P95Ms              float64          `json:"p95_ms"`
	P99Ms              float64          `json:"p99_ms"`
	Seconds            float64          `json:"seconds"`
	FirstFailureAfterS *float64         `json:"first_failure_after_s,omitempty"`
	LastFailureAfterS  *float64         `json:"last_failure_after_s,omitempty"`
}

// Check applies the thresholds in o to s.
func (s Summary) Check(o Options) error {
	var errs []error
	if s.Requests == 0 {
		errs = append(errs, errors.New("no requests were sent"))
	}
	if o.MaxErrorRatio >= 0 && s.ErrorRatio > o.MaxErrorRatio {
		errs = append(errs, fmt.Errorf("error ratio %.4f is above %.4f (%d of %d failed)", s.ErrorRatio, o.MaxErrorRatio, s.Failed, s.Requests))
	}
	if o.MaxP95 > 0 && s.P95Ms > float64(o.MaxP95.Milliseconds()) {
		errs = append(errs, fmt.Errorf("p95 latency %.0fms is above %s", s.P95Ms, o.MaxP95))
	}
	return errors.Join(errs...)
}

// latencies is a fixed-size millisecond histogram, so a run that lasts for weeks (the live
// demo's traffic generator) uses the same memory as one that lasts for seconds.
type latencies [10001]int64 // 0..9999ms, last slot is 10s and over

func (l *latencies) add(d time.Duration) {
	ms := d.Milliseconds()
	if ms >= int64(len(l)-1) {
		ms = int64(len(l) - 1)
	}
	l[ms]++
}

func (l *latencies) quantile(q float64, total int64) float64 {
	if total == 0 {
		return 0
	}
	rank := int64(q*float64(total) + 0.5)
	if rank < 1 {
		rank = 1
	}
	var seen int64
	for ms, n := range l {
		seen += n
		if seen >= rank {
			return float64(ms)
		}
	}
	return float64(len(l) - 1)
}

type recorder struct {
	mu        sync.Mutex
	start     time.Time
	s         Summary
	lat       latencies
	completed int64
}

func (r *recorder) record(status string, version string, ok bool, d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.s.Requests++
	r.s.Statuses[status]++
	if version != "" {
		r.s.Versions[version]++
	}
	if ok {
		r.lat.add(d)
		r.completed++
		return
	}
	r.s.Failed++
	if version != "" {
		r.s.FailuresByVersion[version]++
	}
	at := time.Since(r.start).Seconds()
	if r.s.FirstFailureAfterS == nil {
		r.s.FirstFailureAfterS = &at
	}
	r.s.LastFailureAfterS = &at
}

func (r *recorder) dropped() {
	r.mu.Lock()
	r.s.Dropped++
	r.mu.Unlock()
}

func (r *recorder) snapshot() Summary {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.s
	s.Statuses = clone(r.s.Statuses)
	s.Versions = clone(r.s.Versions)
	s.FailuresByVersion = clone(r.s.FailuresByVersion)
	s.Seconds = time.Since(r.start).Seconds()
	if s.Requests > 0 {
		s.ErrorRatio = float64(s.Failed) / float64(s.Requests)
	}
	s.P50Ms = r.lat.quantile(0.50, r.completed)
	s.P95Ms = r.lat.quantile(0.95, r.completed)
	s.P99Ms = r.lat.quantile(0.99, r.completed)
	return s
}

func clone(m map[string]int64) map[string]int64 {
	c := make(map[string]int64, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

// WaitReady polls o.URL until it answers 2xx, for at most timeout. A smoke test calls it first,
// so it judges a target that is up rather than the seconds before its endpoints exist.
func WaitReady(ctx context.Context, client *http.Client, o Options, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	var last string
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.URL, nil)
		if err != nil {
			return err
		}
		if o.Host != "" {
			req.Host = o.Host
		}
		res, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			if res.StatusCode >= 200 && res.StatusCode < 300 {
				return nil
			}
			last = res.Status
		} else {
			last = err.Error()
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s did not answer 2xx within %s (last: %s)", o.URL, timeout, last)
		case <-tick.C:
		}
	}
}

// Run sends requests at o.RPS until o.Duration passes, o.Requests have been sent or ctx is
// cancelled, waits for the requests in flight, and returns the totals.
func Run(ctx context.Context, client *http.Client, o Options) (Summary, error) {
	if o.RPS <= 0 {
		return Summary{}, errors.New("rps must be above 0")
	}
	if o.Concurrency <= 0 {
		o.Concurrency = 64
	}
	if o.Timeout <= 0 {
		o.Timeout = 2 * time.Second
	}
	if o.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.Duration)
		defer cancel()
	}
	rec := &recorder{start: time.Now(), s: Summary{
		Statuses: map[string]int64{}, Versions: map[string]int64{}, FailuresByVersion: map[string]int64{},
	}}

	var wg sync.WaitGroup
	slots := make(chan struct{}, o.Concurrency)
	tick := time.NewTicker(time.Duration(float64(time.Second) / o.RPS))
	defer tick.Stop()
	var report <-chan time.Time
	if o.ReportEvery > 0 && o.Report != nil {
		t := time.NewTicker(o.ReportEvery)
		defer t.Stop()
		report = t.C
	}

	var sent int64
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case <-report:
			o.Report(rec.snapshot())
		case <-tick.C:
			if o.Requests > 0 && sent >= o.Requests {
				break loop
			}
			select {
			case slots <- struct{}{}:
			default:
				rec.dropped()
				continue
			}
			sent++
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-slots }()
				one(client, o, rec)
			}()
		}
	}
	wg.Wait()
	return rec.snapshot(), nil
}

// one sends a single request. It does not use the run's context: a request that has started
// is allowed to finish, so stopping the generator never shows up as a failed request.
func one(client *http.Client, o Options, rec *recorder) {
	ctx, cancel := context.WithTimeout(context.Background(), o.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.URL, nil)
	if err != nil {
		rec.record("error", "", false, 0)
		return
	}
	if o.Host != "" {
		req.Host = o.Host
	}
	req.Header.Set("User-Agent", "beacon-loadgen")
	start := time.Now()
	res, err := client.Do(req)
	if err != nil {
		rec.record("error", "", false, time.Since(start))
		return
	}
	_, _ = io.Copy(io.Discard, res.Body) // read the whole body, so the connection is reused
	_ = res.Body.Close()
	ok := res.StatusCode >= 200 && res.StatusCode < 300
	rec.record(strconv.Itoa(res.StatusCode), res.Header.Get("X-Beacon-Version"), ok, time.Since(start))
}
