package metrics

import (
	"sync"
	"time"
)

// TimingBreakdown holds the duration of each phase of action execution.
type TimingBreakdown struct {
	MerkleTree   time.Duration `json:"merkle_tree_ms"`
	Upload       time.Duration `json:"upload_ms"`
	QueueWait    time.Duration `json:"queue_wait_ms"`
	InputFetch   time.Duration `json:"input_fetch_ms"`
	Execution    time.Duration `json:"execution_ms"`
	OutputUpload time.Duration `json:"output_upload_ms"`
	Download     time.Duration `json:"download_ms"`
	TotalRemote  time.Duration `json:"total_remote_ms"`
}

// ActionRecord holds the result and timing of a single action.
type ActionRecord struct {
	Index         int             `json:"index"`
	WorkerID      int             `json:"worker_id"`
	StartTime     time.Time       `json:"start_time"`
	EndTime       time.Time       `json:"end_time"`
	TotalDuration time.Duration   `json:"total_duration_ms"`
	Success       bool            `json:"success"`
	ExitCode      int             `json:"exit_code"`
	Error         string          `json:"error,omitempty"`
	Timings       TimingBreakdown `json:"timings"`

	Stdout            string            `json:"stdout,omitempty"`
	Stderr            string            `json:"stderr,omitempty"`
	OutputFileDigests map[string]string `json:"output_file_digests,omitempty"`
	OutputDirDigests  map[string]string `json:"output_dir_digests,omitempty"`
	StdoutDigest      string            `json:"stdout_digest,omitempty"`
	StderrDigest      string            `json:"stderr_digest,omitempty"`
}

// ConcurrencyEvent records when the concurrency level changed.
type ConcurrencyEvent struct {
	Timestamp   time.Time `json:"timestamp"`
	Concurrency int       `json:"concurrency"`
}

// Collector is a thread-safe aggregator of action records.
type Collector struct {
	mu             sync.Mutex
	records        []ActionRecord
	concurrencyLog []ConcurrencyEvent
	benchmarkStart time.Time
}

// NewCollector creates a new Collector.
func NewCollector() *Collector {
	return &Collector{
		benchmarkStart: time.Now(),
	}
}

// Record adds an action record. Safe for concurrent use.
func (c *Collector) Record(r ActionRecord) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.records = append(c.records, r)
}

// RecordConcurrencyChange logs a change in concurrency level.
func (c *Collector) RecordConcurrencyChange(t time.Time, level int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.concurrencyLog = append(c.concurrencyLog, ConcurrencyEvent{
		Timestamp:   t,
		Concurrency: level,
	})
}

// BenchmarkStart returns when the benchmark started.
func (c *Collector) BenchmarkStart() time.Time {
	return c.benchmarkStart
}

// Snapshot returns a copy of all collected data.
func (c *Collector) Snapshot() ([]ActionRecord, []ConcurrencyEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	records := make([]ActionRecord, len(c.records))
	copy(records, c.records)
	events := make([]ConcurrencyEvent, len(c.concurrencyLog))
	copy(events, c.concurrencyLog)
	return records, events
}
