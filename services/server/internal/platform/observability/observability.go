// Package observability provides logging and metrics setup.
package observability

import (
	"log/slog"
	"os"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// NewLogger returns a structured JSON logger. In dev it uses text for readability.
// The handler is wrapped so WARN+ records are also captured into an in-memory
// ring buffer (see RecentErrors), which the admin System page surfaces.
func NewLogger(env string) *slog.Logger {
	level := slog.LevelInfo
	var base slog.Handler
	if env == "dev" {
		level = slog.LevelDebug
		base = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	} else {
		base = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	}
	return slog.New(ringHandler{Handler: base})
}

// Metrics holds the application's Prometheus collectors.
type Metrics struct {
	Registry     *prometheus.Registry
	HTTPRequests *prometheus.CounterVec
	HTTPDuration *prometheus.HistogramVec

	CallSetupMs  prometheus.Histogram
	CallJitterMs prometheus.Histogram
	CallLossPct  prometheus.Histogram
	ICEResults   *prometheus.CounterVec // label: result=success|fail
	NonRelay     prometheus.Counter
}

// NewMetrics creates and registers the core metrics on a dedicated registry.
func NewMetrics() *Metrics {
	reg := prometheus.NewRegistry()
	factory := promauto.With(reg)
	return &Metrics{
		Registry: reg,
		HTTPRequests: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total HTTP requests by path, method and status.",
		}, []string{"path", "method", "status"}),
		HTTPDuration: factory.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"path", "method"}),
		CallSetupMs: factory.NewHistogram(prometheus.HistogramOpts{
			Name:    "call_setup_ms",
			Help:    "WebRTC call setup time in milliseconds.",
			Buckets: []float64{500, 1000, 1500, 2000, 3000, 5000, 10000},
		}),
		CallJitterMs: factory.NewHistogram(prometheus.HistogramOpts{
			Name:    "call_jitter_ms",
			Help:    "Inbound audio jitter in milliseconds.",
			Buckets: []float64{5, 10, 20, 40, 80, 160},
		}),
		CallLossPct: factory.NewHistogram(prometheus.HistogramOpts{
			Name:    "call_packet_loss_pct",
			Help:    "Inbound packet loss percentage.",
			Buckets: []float64{0.1, 0.5, 1, 2, 5, 10},
		}),
		ICEResults: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "call_ice_results_total",
			Help: "ICE connection outcomes.",
		}, []string{"result"}),
		NonRelay: factory.NewCounter(prometheus.CounterOpts{
			Name: "call_non_relay_total",
			Help: "Calls observed not using relay/relay (anonymity violation signal).",
		}),
	}
}

// ObserveCallSetup records a call setup time sample (ms).
func (m *Metrics) ObserveCallSetup(ms float64) { m.CallSetupMs.Observe(ms) }

// ObserveJitter records an inbound jitter sample (ms).
func (m *Metrics) ObserveJitter(ms float64) { m.CallJitterMs.Observe(ms) }

// ObserveLoss records an inbound packet-loss sample (pct).
func (m *Metrics) ObserveLoss(pct float64) { m.CallLossPct.Observe(pct) }

// IncICE increments the ICE outcome counter.
func (m *Metrics) IncICE(success bool) {
	result := "fail"
	if success {
		result = "success"
	}
	m.ICEResults.WithLabelValues(result).Inc()
}

// IncNonRelay increments the non-relay (anonymity violation) counter.
func (m *Metrics) IncNonRelay() { m.NonRelay.Inc() }
