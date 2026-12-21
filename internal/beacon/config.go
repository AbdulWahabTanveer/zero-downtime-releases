// Package beacon is a small HTTP service that reports which release answered a request.
// It exists to be released: it has the probes, metrics and shutdown behaviour a progressive
// delivery controller relies on, and a fault switch so a bad release can be demonstrated.
package beacon

import (
	"fmt"
	"strconv"
	"time"
)

// Config is read from the environment once at startup.
type Config struct {
	Port    string // PORT
	Version string // APP_VERSION: shown on the page, set on every metric
	Commit  string // GIT_SHA
	Color   string // APP_COLOR: a CSS colour for the page, so two releases are easy to tell apart
	Pod     string // POD_NAME, from the downward API

	// Fault injection, for demonstrating a bad release. Applies to user routes only, never to
	// probes or /metrics: a release that serves errors but passes its probes is exactly the
	// failure that readiness checks miss and metric analysis catches.
	FaultErrorRate float64       // FAULT_ERROR_RATE: share of requests answered with 500, 0..1
	FaultLatency   time.Duration // FAULT_LATENCY: added to every user request, e.g. 400ms

	// ShutdownDelay is how long to keep serving after readiness starts failing. On Kubernetes
	// the preStop hook already waits, so it defaults to 0.
	ShutdownDelay time.Duration // SHUTDOWN_DELAY
	// ShutdownTimeout bounds how long in-flight requests may take to finish. Keep it below
	// terminationGracePeriodSeconds minus the preStop wait.
	ShutdownTimeout time.Duration // SHUTDOWN_TIMEOUT
}

// ConfigFromEnv builds a Config from getenv (os.Getenv in production) and rejects bad values,
// so a typo in a fault setting fails the pod at startup instead of silently doing nothing.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	c := Config{
		Port:            or(getenv("PORT"), "8080"),
		Version:         or(getenv("APP_VERSION"), "dev"),
		Commit:          or(getenv("GIT_SHA"), "local"),
		Color:           or(getenv("APP_COLOR"), "blue"),
		Pod:             or(getenv("POD_NAME"), "local"),
		ShutdownTimeout: 20 * time.Second,
	}
	var err error
	if v := getenv("FAULT_ERROR_RATE"); v != "" {
		if c.FaultErrorRate, err = strconv.ParseFloat(v, 64); err != nil || c.FaultErrorRate < 0 || c.FaultErrorRate > 1 {
			return c, fmt.Errorf("FAULT_ERROR_RATE must be a number from 0 to 1, got %q", v)
		}
	}
	durations := []struct {
		name string
		dst  *time.Duration
	}{
		{"FAULT_LATENCY", &c.FaultLatency},
		{"SHUTDOWN_DELAY", &c.ShutdownDelay},
		{"SHUTDOWN_TIMEOUT", &c.ShutdownTimeout},
	}
	for _, d := range durations {
		v := getenv(d.name)
		if v == "" {
			continue
		}
		if *d.dst, err = time.ParseDuration(v); err != nil || *d.dst < 0 {
			return c, fmt.Errorf("%s must be a duration such as 250ms or 5s, got %q", d.name, v)
		}
	}
	if _, ok := colors[c.Color]; !ok {
		return c, fmt.Errorf("APP_COLOR must be one of %s, got %q", colorNames(), c.Color)
	}
	return c, nil
}

// A fixed palette keeps the page readable and avoids putting arbitrary input into CSS.
var colors = map[string]string{
	"blue":   "#2563eb",
	"green":  "#16a34a",
	"purple": "#7c3aed",
	"orange": "#ea580c",
	"teal":   "#0d9488",
	"red":    "#dc2626",
}

func colorNames() string { return "blue, green, purple, orange, teal, red" }

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
