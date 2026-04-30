package observability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

// NewMetricsRegistry returns a fresh Prometheus registry pre-loaded with the
// Go runtime and process collectors. Callers register their own metrics
// against the returned registry; cmd/api wires up the /metrics handler.
//
// We do NOT use prometheus.DefaultRegisterer to avoid leaking metric
// registration across test packages.
func NewMetricsRegistry() *prometheus.Registry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	return reg
}
