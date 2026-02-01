package benchmark

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bazelbuild/remote-apis-sdks/go/pkg/command"
	"github.com/bazelbuild/remote-apis-sdks/go/pkg/digest"

	"github.com/gfleury/greb/pkg/action"
	"github.com/gfleury/greb/pkg/client"
	"github.com/gfleury/greb/pkg/config"
	"github.com/gfleury/greb/pkg/metrics"
)

// Orchestrator manages the benchmark execution with ramp-up concurrency.
type Orchestrator struct {
	cfg       *config.Config
	client    client.Executor
	collector *metrics.Collector
	builder   *action.Builder
}

// NewOrchestrator creates a new Orchestrator.
func NewOrchestrator(cfg *config.Config, executor client.Executor, collector *metrics.Collector) *Orchestrator {
	return &Orchestrator{
		cfg:       cfg,
		client:    executor,
		collector: collector,
	}
}

// Run executes the full benchmark with ramp-up concurrency.
//
// A buffered channel holds all action indices. Workers consume from
// this channel. A ticker adds new workers at RampInterval until
// MaxConcurrency is reached.
func (o *Orchestrator) Run(ctx context.Context) error {
	builder, err := action.NewBuilder(o.cfg)
	if err != nil {
		return fmt.Errorf("initializing action builder: %w", err)
	}
	o.builder = builder

	actionCh := make(chan int, o.cfg.TotalActions)
	for i := 0; i < o.cfg.TotalActions; i++ {
		actionCh <- i
	}
	close(actionCh)

	var wg sync.WaitGroup
	var workerCount int32

	workerFn := func(workerID int) {
		defer wg.Done()
		for actionIdx := range actionCh {
			if ctx.Err() != nil {
				return
			}
			o.executeOne(ctx, workerID, actionIdx)
		}
	}

	// Launch initial workers.
	for i := 0; i < o.cfg.RampStart; i++ {
		wg.Add(1)
		wid := int(atomic.AddInt32(&workerCount, 1))
		go workerFn(wid)
	}
	currentWorkers := o.cfg.RampStart
	o.collector.RecordConcurrencyChange(time.Now(), currentWorkers)
	fmt.Fprintf(os.Stderr, "[greb] Started with %d concurrent workers\n", currentWorkers)

	// Ramp-up: add workers at intervals until max concurrency.
	if currentWorkers < o.cfg.MaxConcurrency {
		ticker := time.NewTicker(o.cfg.RampInterval)
		done := make(chan struct{})

		go func() {
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					if ctx.Err() != nil {
						return
					}
					toAdd := o.cfg.RampStep
					if currentWorkers+toAdd > o.cfg.MaxConcurrency {
						toAdd = o.cfg.MaxConcurrency - currentWorkers
					}
					if toAdd <= 0 {
						return
					}
					for i := 0; i < toAdd; i++ {
						wg.Add(1)
						wid := int(atomic.AddInt32(&workerCount, 1))
						go workerFn(wid)
					}
					currentWorkers += toAdd
					o.collector.RecordConcurrencyChange(time.Now(), currentWorkers)
					fmt.Fprintf(os.Stderr, "[greb] Ramped up to %d concurrent workers\n", currentWorkers)
					if currentWorkers >= o.cfg.MaxConcurrency {
						return
					}
				case <-done:
					return
				case <-ctx.Done():
					return
				}
			}
		}()

		wg.Wait()
		close(done)
	} else {
		wg.Wait()
	}

	return nil
}

func (o *Orchestrator) executeOne(ctx context.Context, workerID, actionIdx int) {
	cmd := o.builder.Build(actionIdx)
	start := time.Now()

	collectOutputs := o.cfg.CollectOutputs || o.cfg.PrintOutputs || o.cfg.StreamOutputs
	var streamTo io.Writer
	if o.cfg.StreamOutputs {
		streamTo = os.Stderr
	}
	execOut := o.client.ExecuteAction(ctx, cmd, collectOutputs, streamTo)
	result := execOut.Result
	metadata := execOut.Metadata

	record := metrics.ActionRecord{
		Index:     actionIdx,
		WorkerID:  workerID,
		StartTime: start,
		EndTime:   time.Now(),
		Success:   result != nil && result.IsOk(),
	}
	record.TotalDuration = record.EndTime.Sub(record.StartTime)

	if result != nil {
		record.ExitCode = result.ExitCode
		if result.Err != nil {
			record.Error = result.Err.Error()
		}
	} else {
		record.Error = "nil result"
	}

	if metadata != nil && metadata.EventTimes != nil {
		record.Timings = metrics.TimingBreakdown{
			MerkleTree:   durationFromInterval(metadata.EventTimes["ComputeMerkleTree"]),
			Upload:       durationFromInterval(metadata.EventTimes["UploadInputs"]),
			QueueWait:    durationFromInterval(metadata.EventTimes["ServerQueued"]),
			InputFetch:   durationFromInterval(metadata.EventTimes["ServerWorkerInputFetch"]),
			Execution:    durationFromInterval(metadata.EventTimes["ServerWorkerExecution"]),
			OutputUpload: durationFromInterval(metadata.EventTimes["ServerWorkerOutputUpload"]),
			Download:     durationFromInterval(metadata.EventTimes["DownloadResults"]),
			TotalRemote:  durationFromInterval(metadata.EventTimes["ExecuteRemotely"]),
		}
	}

	if collectOutputs {
		if len(execOut.Stdout) > 0 {
			record.Stdout = string(execOut.Stdout)
		}
		if len(execOut.Stderr) > 0 {
			record.Stderr = string(execOut.Stderr)
		}
	}

	if collectOutputs && metadata != nil {
		record.OutputFileDigests = formatDigestMap(metadata.OutputFileDigests, o.cfg.BrowserURL, o.cfg.InstanceName)
		record.OutputDirDigests = formatDigestMap(metadata.OutputDirectoryDigests, o.cfg.BrowserURL, o.cfg.InstanceName)
		record.StdoutDigest = formatDigest(metadata.StdoutDigest, o.cfg.BrowserURL, o.cfg.InstanceName)
		record.StderrDigest = formatDigest(metadata.StderrDigest, o.cfg.BrowserURL, o.cfg.InstanceName)
	}

	o.collector.Record(record)

	if o.cfg.PrintOutputs {
		fmt.Fprintf(os.Stderr, "\n--- Action %d stdout ---\n%s", actionIdx, string(execOut.Stdout))
		fmt.Fprintf(os.Stderr, "--- Action %d stderr ---\n%s", actionIdx, string(execOut.Stderr))
	}

	if o.cfg.Verbose {
		status := "OK"
		if !record.Success {
			status = fmt.Sprintf("FAIL (exit=%d)", record.ExitCode)
			if record.Error != "" {
				status += ": " + record.Error
			}
		}
		fmt.Fprintf(os.Stderr, "[greb] Action %d (worker %d): %s total=%v upload=%v queue=%v exec=%v\n",
			actionIdx, workerID, status,
			record.TotalDuration, record.Timings.Upload,
			record.Timings.QueueWait, record.Timings.Execution)
	}
}

func formatDigest(d digest.Digest, browserURL, instanceName string) string {
	if d.Hash == "" {
		return ""
	}
	if browserURL != "" {
		return fmt.Sprintf("%s/blobs/%s/%s/%d/", strings.TrimRight(browserURL, "/"), instanceName, d.Hash, d.Size)
	}
	return d.String()
}

func formatDigestMap(m map[string]digest.Digest, browserURL, instanceName string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, d := range m {
		out[k] = formatDigest(d, browserURL, instanceName)
	}
	return out
}

func durationFromInterval(ti *command.TimeInterval) time.Duration {
	if ti == nil || ti.From.IsZero() || ti.To.IsZero() {
		return 0
	}
	return ti.To.Sub(ti.From)
}
