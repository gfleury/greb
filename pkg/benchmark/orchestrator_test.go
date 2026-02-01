package benchmark

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/bazelbuild/remote-apis-sdks/go/pkg/command"

	"github.com/gfleury/greb/pkg/client"
	"github.com/gfleury/greb/pkg/config"
	"github.com/gfleury/greb/pkg/metrics"
)

// call records arguments passed to a single ExecuteAction invocation.
type call struct {
	collectOutputs bool
	streamTo       io.Writer
}

// mockExecutor implements client.Executor for testing.
type mockExecutor struct {
	mu    sync.Mutex
	calls []call

	// Configurable response.
	stdout []byte
	stderr []byte
}

func (m *mockExecutor) ExecuteAction(_ context.Context, _ *command.Command, collectOutputs bool, streamTo io.Writer) *client.ExecutionOutput {
	m.mu.Lock()
	m.calls = append(m.calls, call{collectOutputs: collectOutputs, streamTo: streamTo})
	m.mu.Unlock()

	out := &client.ExecutionOutput{
		Result:   &command.Result{ExitCode: 0, Status: command.SuccessResultStatus},
		Metadata: &command.Metadata{},
	}
	if collectOutputs {
		out.Stdout = m.stdout
		out.Stderr = m.stderr
	}
	return out
}

func (m *mockExecutor) Close() error { return nil }

func (m *mockExecutor) getCalls() []call {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]call, len(m.calls))
	copy(cp, m.calls)
	return cp
}

func baseCfg() *config.Config {
	return &config.Config{
		Command:        []string{"/bin/echo", "hello"},
		TotalActions:   1,
		MaxConcurrency: 10,
		RampStart:      1,
		RampStep:       1,
		RampInterval:   100 * time.Millisecond,
		SaltMode:       config.SaltModeEnv,
		Timeout:        time.Minute,
	}
}

func TestExecuteOne_PrintOutputs(t *testing.T) {
	cfg := baseCfg()
	cfg.PrintOutputs = true

	mock := &mockExecutor{stdout: []byte("out"), stderr: []byte("err")}
	collector := metrics.NewCollector()
	orch := NewOrchestrator(cfg, mock, collector)

	// executeOne needs a builder; Run initialises it, so we use Run with 1 action.
	cfg.TotalActions = 1
	if err := orch.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}

	calls := mock.getCalls()
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(calls))
	}
	if !calls[0].collectOutputs {
		t.Error("expected collectOutputs=true when PrintOutputs is set")
	}

	records, _ := collector.Snapshot()
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	if records[0].Stdout != "out" {
		t.Errorf("record stdout = %q, want %q", records[0].Stdout, "out")
	}
	if records[0].Stderr != "err" {
		t.Errorf("record stderr = %q, want %q", records[0].Stderr, "err")
	}
}

func TestExecuteOne_StreamOutputs(t *testing.T) {
	cfg := baseCfg()
	cfg.StreamOutputs = true

	mock := &mockExecutor{stdout: []byte("streamed"), stderr: []byte("also streamed")}
	collector := metrics.NewCollector()
	orch := NewOrchestrator(cfg, mock, collector)

	cfg.TotalActions = 1
	if err := orch.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}

	calls := mock.getCalls()
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(calls))
	}
	if !calls[0].collectOutputs {
		t.Error("expected collectOutputs=true when StreamOutputs is set")
	}
	if calls[0].streamTo == nil {
		t.Error("expected streamTo to be non-nil when StreamOutputs is set")
	}
}

func TestExecuteOne_NoOutputs(t *testing.T) {
	cfg := baseCfg()

	mock := &mockExecutor{stdout: []byte("invisible"), stderr: []byte("invisible")}
	collector := metrics.NewCollector()
	orch := NewOrchestrator(cfg, mock, collector)

	cfg.TotalActions = 1
	if err := orch.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}

	calls := mock.getCalls()
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(calls))
	}
	if calls[0].collectOutputs {
		t.Error("expected collectOutputs=false when no output flags set")
	}
	if calls[0].streamTo != nil {
		t.Error("expected streamTo=nil when StreamOutputs is not set")
	}

	records, _ := collector.Snapshot()
	if records[0].Stdout != "" {
		t.Errorf("record stdout = %q, want empty", records[0].Stdout)
	}
	if records[0].Stderr != "" {
		t.Errorf("record stderr = %q, want empty", records[0].Stderr)
	}
}

func TestRun_RampUp(t *testing.T) {
	cfg := baseCfg()
	cfg.TotalActions = 5
	cfg.MaxConcurrency = 3
	cfg.RampStart = 1
	cfg.RampStep = 1
	cfg.RampInterval = 50 * time.Millisecond

	mock := &mockExecutor{}
	collector := metrics.NewCollector()
	orch := NewOrchestrator(cfg, mock, collector)

	if err := orch.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}

	calls := mock.getCalls()
	if len(calls) != 5 {
		t.Errorf("expected 5 calls, got %d", len(calls))
	}

	records, events := collector.Snapshot()
	if len(records) != 5 {
		t.Errorf("expected 5 records, got %d", len(records))
	}
	for i, r := range records {
		if !r.Success {
			t.Errorf("record %d not successful", i)
		}
	}

	// At least the initial concurrency event should be recorded.
	if len(events) < 1 {
		t.Fatal("expected at least 1 concurrency event")
	}
	if events[0].Concurrency != 1 {
		t.Errorf("first concurrency event = %d, want 1", events[0].Concurrency)
	}
}
