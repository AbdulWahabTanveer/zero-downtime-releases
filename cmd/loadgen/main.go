// Command loadgen sends steady GET traffic and prints a JSON summary when it stops (after
// -duration, after -requests, or on SIGTERM/SIGINT). It exits 1 when a threshold is broken.
//
//	loadgen -url http://127.0.0.1:8080/api/version -host beacon.ci.local -rps 20
//	loadgen -url http://beacon-preview/api/version -rps 20 -duration 20s -max-error-ratio 0.01 -max-p95 300ms
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AbdulWahabTanveer/zero-downtime-releases/internal/loadgen"
)

func main() {
	var o loadgen.Options
	var out string
	var wait time.Duration
	flag.DurationVar(&wait, "wait", 0, "first wait up to this long for the URL to answer 2xx, then start counting (0: start at once)")
	flag.StringVar(&o.URL, "url", "http://127.0.0.1:8080/api/version", "URL to GET")
	flag.StringVar(&o.Host, "host", "", "Host header to send (for routing through an ingress)")
	flag.Float64Var(&o.RPS, "rps", 20, "requests per second")
	flag.DurationVar(&o.Duration, "duration", 0, "stop after this long (0: run until stopped)")
	flag.Int64Var(&o.Requests, "requests", 0, "stop after this many requests (0: no limit)")
	flag.DurationVar(&o.Timeout, "timeout", 2*time.Second, "timeout for each request")
	flag.IntVar(&o.Concurrency, "concurrency", 64, "requests in flight at most")
	flag.Float64Var(&o.MaxErrorRatio, "max-error-ratio", -1, "exit 1 if the error ratio is above this (negative: no check)")
	flag.DurationVar(&o.MaxP95, "max-p95", 0, "exit 1 if p95 latency is above this (0: no check)")
	flag.DurationVar(&o.ReportEvery, "report-every", 0, "print running totals to stderr this often (0: only at the end)")
	flag.StringVar(&out, "out", "", "also write the summary to this file")
	flag.Parse()

	o.Report = func(s loadgen.Summary) { emit(os.Stderr, "running", s) }
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	// Keep-alive connections, like a browser or a proxy would use.
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: o.Concurrency, IdleConnTimeout: 30 * time.Second}}
	if wait > 0 {
		if err := loadgen.WaitReady(ctx, client, o, wait); err != nil {
			fmt.Fprintln(os.Stderr, "loadgen:", err)
			os.Exit(1)
		}
	}
	s, err := loadgen.Run(ctx, client, o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadgen:", err)
		os.Exit(2)
	}
	emit(os.Stdout, "done", s)
	if out != "" {
		b, _ := json.MarshalIndent(s, "", "  ")
		if err := os.WriteFile(out, append(b, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "loadgen:", err)
			os.Exit(2)
		}
	}
	if err := s.Check(o); err != nil {
		fmt.Fprintln(os.Stderr, "loadgen: check failed:", err)
		os.Exit(1)
	}
}

func emit(f *os.File, phase string, s loadgen.Summary) {
	b, _ := json.Marshal(struct {
		Phase string `json:"phase"`
		loadgen.Summary
	}{phase, s})
	fmt.Fprintln(f, string(b))
}
