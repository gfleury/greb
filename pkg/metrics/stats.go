package metrics

import (
	"math"
	"sort"
	"time"
)

// SummaryStats holds aggregate statistics.
type SummaryStats struct {
	TotalActions int     `json:"total_actions"`
	SuccessCount int     `json:"success_count"`
	FailureCount int     `json:"failure_count"`
	SuccessRate  float64 `json:"success_rate_pct"`

	P50Latency  time.Duration `json:"p50_latency_ms"`
	P95Latency  time.Duration `json:"p95_latency_ms"`
	P99Latency  time.Duration `json:"p99_latency_ms"`
	MeanLatency time.Duration `json:"mean_latency_ms"`
	MinLatency  time.Duration `json:"min_latency_ms"`
	MaxLatency  time.Duration `json:"max_latency_ms"`

	P50Upload    time.Duration `json:"p50_upload_ms"`
	P50QueueWait time.Duration `json:"p50_queue_wait_ms"`
	P50Execution time.Duration `json:"p50_execution_ms"`
	P50Download  time.Duration `json:"p50_download_ms"`

	TotalDuration   time.Duration `json:"total_duration_ms"`
	Throughput      float64       `json:"throughput_actions_per_sec"`
	PeakConcurrency int           `json:"peak_concurrency"`
}

// ComputeStats computes aggregate statistics from action records.
func ComputeStats(records []ActionRecord, events []ConcurrencyEvent) SummaryStats {
	stats := SummaryStats{
		TotalActions: len(records),
	}

	if len(records) == 0 {
		return stats
	}

	var (
		latencies  []time.Duration
		uploads    []time.Duration
		queues     []time.Duration
		executions []time.Duration
		downloads  []time.Duration
		totalNs    int64
		earliest   = records[0].StartTime
		latest     = records[0].EndTime
	)

	for _, r := range records {
		if r.Success {
			stats.SuccessCount++
		} else {
			stats.FailureCount++
		}

		latencies = append(latencies, r.TotalDuration)
		uploads = append(uploads, r.Timings.Upload)
		queues = append(queues, r.Timings.QueueWait)
		executions = append(executions, r.Timings.Execution)
		downloads = append(downloads, r.Timings.Download)
		totalNs += r.TotalDuration.Nanoseconds()

		if r.StartTime.Before(earliest) {
			earliest = r.StartTime
		}
		if r.EndTime.After(latest) {
			latest = r.EndTime
		}
	}

	stats.SuccessRate = float64(stats.SuccessCount) / float64(stats.TotalActions) * 100

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	stats.P50Latency = percentile(latencies, 50)
	stats.P95Latency = percentile(latencies, 95)
	stats.P99Latency = percentile(latencies, 99)
	stats.MinLatency = latencies[0]
	stats.MaxLatency = latencies[len(latencies)-1]
	stats.MeanLatency = time.Duration(totalNs / int64(len(records)))

	sort.Slice(uploads, func(i, j int) bool { return uploads[i] < uploads[j] })
	stats.P50Upload = percentile(uploads, 50)

	sort.Slice(queues, func(i, j int) bool { return queues[i] < queues[j] })
	stats.P50QueueWait = percentile(queues, 50)

	sort.Slice(executions, func(i, j int) bool { return executions[i] < executions[j] })
	stats.P50Execution = percentile(executions, 50)

	sort.Slice(downloads, func(i, j int) bool { return downloads[i] < downloads[j] })
	stats.P50Download = percentile(downloads, 50)

	stats.TotalDuration = latest.Sub(earliest)
	if stats.TotalDuration > 0 {
		stats.Throughput = float64(stats.TotalActions) / stats.TotalDuration.Seconds()
	}

	for _, e := range events {
		if e.Concurrency > stats.PeakConcurrency {
			stats.PeakConcurrency = e.Concurrency
		}
	}

	return stats
}

// percentile computes the p-th percentile from a sorted slice using nearest-rank.
func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	idx := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
