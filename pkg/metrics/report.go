package metrics

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/gfleury/greb/pkg/config"
)

// BenchmarkReport is the complete JSON-serializable output.
type BenchmarkReport struct {
	Config      ReportConfig       `json:"config"`
	Summary     SummaryStats       `json:"summary"`
	Actions     []ActionRecord     `json:"actions"`
	Concurrency []ConcurrencyEvent `json:"concurrency_events"`
}

// ReportConfig captures the benchmark parameters for reproducibility.
type ReportConfig struct {
	Endpoint       string `json:"endpoint"`
	InstanceName   string `json:"instance_name"`
	Command        string `json:"command"`
	TotalActions   int    `json:"total_actions"`
	MaxConcurrency int    `json:"max_concurrency"`
	RampStart      int    `json:"ramp_start"`
	RampStep       int    `json:"ramp_step"`
	RampInterval   string `json:"ramp_interval"`
	SaltMode       string `json:"salt_mode"`
}

// Reporter generates benchmark reports.
type Reporter struct {
	collector *Collector
	cfg       *config.Config
}

// NewReporter creates a new Reporter.
func NewReporter(c *Collector, cfg *config.Config) *Reporter {
	return &Reporter{collector: c, cfg: cfg}
}

// PrintSummary writes a human-readable summary to w.
func (r *Reporter) PrintSummary(w io.Writer) {
	records, events := r.collector.Snapshot()
	stats := ComputeStats(records, events)

	fmt.Fprintf(w, "\n=== greb Benchmark Results ===\n\n")
	fmt.Fprintf(w, "Total actions:    %d\n", stats.TotalActions)
	fmt.Fprintf(w, "Successful:       %d (%.1f%%)\n", stats.SuccessCount, stats.SuccessRate)
	fmt.Fprintf(w, "Failed:           %d\n", stats.FailureCount)
	fmt.Fprintf(w, "Total duration:   %s\n", stats.TotalDuration)
	fmt.Fprintf(w, "Throughput:       %.2f actions/sec\n", stats.Throughput)
	fmt.Fprintf(w, "Peak concurrency: %d\n\n", stats.PeakConcurrency)

	fmt.Fprintf(w, "--- End-to-End Latency ---\n")
	fmt.Fprintf(w, "  Min:    %s\n", stats.MinLatency)
	fmt.Fprintf(w, "  Mean:   %s\n", stats.MeanLatency)
	fmt.Fprintf(w, "  P50:    %s\n", stats.P50Latency)
	fmt.Fprintf(w, "  P95:    %s\n", stats.P95Latency)
	fmt.Fprintf(w, "  P99:    %s\n", stats.P99Latency)
	fmt.Fprintf(w, "  Max:    %s\n\n", stats.MaxLatency)

	fmt.Fprintf(w, "--- Phase Breakdown (p50) ---\n")
	fmt.Fprintf(w, "  Upload:     %s\n", stats.P50Upload)
	fmt.Fprintf(w, "  Queue:      %s\n", stats.P50QueueWait)
	fmt.Fprintf(w, "  Execution:  %s\n", stats.P50Execution)
	fmt.Fprintf(w, "  Download:   %s\n\n", stats.P50Download)
}

// WriteJSON writes the full report to a JSON file.
func (r *Reporter) WriteJSON(path string) error {
	records, events := r.collector.Snapshot()
	stats := ComputeStats(records, events)

	report := BenchmarkReport{
		Config: ReportConfig{
			Endpoint:       r.cfg.Endpoint,
			InstanceName:   r.cfg.InstanceName,
			Command:        strings.Join(r.cfg.Command, " "),
			TotalActions:   r.cfg.TotalActions,
			MaxConcurrency: r.cfg.MaxConcurrency,
			RampStart:      r.cfg.RampStart,
			RampStep:       r.cfg.RampStep,
			RampInterval:   r.cfg.RampInterval.String(),
			SaltMode:       string(r.cfg.SaltMode),
		},
		Summary:     stats,
		Actions:     records,
		Concurrency: events,
	}

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}
