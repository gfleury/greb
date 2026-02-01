package integration

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bazelbuild/remote-apis-sdks/go/pkg/client"
	"github.com/bazelbuild/remote-apis-sdks/go/pkg/digest"
	"github.com/bazelbuild/remote-apis-sdks/go/pkg/fakes"
	repb "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
	bsgrpc "google.golang.org/genproto/googleapis/bytestream"
	bspb "google.golang.org/genproto/googleapis/bytestream"
	oppb "google.golang.org/genproto/googleapis/longrunning"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/gfleury/greb/pkg/benchmark"
	grebclient "github.com/gfleury/greb/pkg/client"
	"github.com/gfleury/greb/pkg/config"
	"github.com/gfleury/greb/pkg/metrics"
)

// ---------------------------------------------------------------------------
// Fake Execution + Capabilities gRPC service
// ---------------------------------------------------------------------------

type testExecServer struct {
	repb.UnimplementedExecutionServer
	repb.UnimplementedCapabilitiesServer

	stdoutRaw string
	stderrRaw string
	exitCode  int32
	calls     int32
}

func (s *testExecServer) GetCapabilities(_ context.Context, _ *repb.GetCapabilitiesRequest) (*repb.ServerCapabilities, error) {
	dgFn := digest.GetDigestFunction()
	return &repb.ServerCapabilities{
		ExecutionCapabilities: &repb.ExecutionCapabilities{
			DigestFunction: dgFn,
			ExecEnabled:    true,
		},
		CacheCapabilities: &repb.CacheCapabilities{
			DigestFunctions: []repb.DigestFunction_Value{dgFn},
			ActionCacheUpdateCapabilities: &repb.ActionCacheUpdateCapabilities{
				UpdateEnabled: true,
			},
			MaxBatchTotalSizeBytes:      client.DefaultMaxBatchSize,
			SymlinkAbsolutePathStrategy: repb.SymlinkAbsolutePathStrategy_DISALLOWED,
		},
	}, nil
}

func (s *testExecServer) Execute(_ *repb.ExecuteRequest, stream repb.Execution_ExecuteServer) error {
	now := timestamppb.Now()
	ar := &repb.ActionResult{
		ExitCode:  s.exitCode,
		StdoutRaw: []byte(s.stdoutRaw),
		StderrRaw: []byte(s.stderrRaw),
		ExecutionMetadata: &repb.ExecutedActionMetadata{
			QueuedTimestamp:                now,
			WorkerStartTimestamp:           now,
			WorkerCompletedTimestamp:       now,
			InputFetchStartTimestamp:       now,
			InputFetchCompletedTimestamp:   now,
			ExecutionStartTimestamp:        now,
			ExecutionCompletedTimestamp:    now,
			OutputUploadStartTimestamp:     now,
			OutputUploadCompletedTimestamp: now,
		},
	}
	execResp := &repb.ExecuteResponse{Result: ar, Status: status.New(codes.OK, "").Proto()}
	any, err := anypb.New(execResp)
	if err != nil {
		return err
	}
	if err := stream.Send(&oppb.Operation{
		Name:   "fake-op",
		Done:   true,
		Result: &oppb.Operation_Response{Response: any},
	}); err != nil {
		return err
	}
	atomic.AddInt32(&s.calls, 1)
	return nil
}

func (s *testExecServer) WaitExecution(_ *repb.WaitExecutionRequest, _ repb.Execution_WaitExecutionServer) error {
	return status.Errorf(codes.Unimplemented, "not implemented")
}

func (s *testExecServer) executeCalls() int {
	return int(atomic.LoadInt32(&s.calls))
}

// ---------------------------------------------------------------------------
// Composite fake server
// ---------------------------------------------------------------------------

type testServer struct {
	cas  *fakes.CAS
	ac   *fakes.ActionCache
	exec *testExecServer

	lis net.Listener
	srv *grpc.Server
}

// ByteStream delegation to CAS.
func (s *testServer) Read(req *bspb.ReadRequest, stream bsgrpc.ByteStream_ReadServer) error {
	return s.cas.Read(req, stream)
}

func (s *testServer) Write(stream bsgrpc.ByteStream_WriteServer) error {
	return s.cas.Write(stream)
}

func (s *testServer) QueryWriteStatus(context.Context, *bspb.QueryWriteStatusRequest) (*bspb.QueryWriteStatusResponse, error) {
	return nil, status.Error(codes.Unimplemented, "not implemented")
}

func startFakeREServer(t *testing.T, stdout, stderr string) *testServer {
	t.Helper()
	cas := fakes.NewCAS()
	ac := fakes.NewActionCache()
	exec := &testExecServer{stdoutRaw: stdout, stderrRaw: stderr}

	lis, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	srv := grpc.NewServer()
	ts := &testServer{cas: cas, ac: ac, exec: exec, lis: lis, srv: srv}

	bsgrpc.RegisterByteStreamServer(srv, ts)
	repb.RegisterContentAddressableStorageServer(srv, cas)
	repb.RegisterActionCacheServer(srv, ac)
	repb.RegisterCapabilitiesServer(srv, exec)
	repb.RegisterExecutionServer(srv, exec)

	go srv.Serve(lis)
	t.Cleanup(func() {
		srv.Stop()
		lis.Close()
	})
	return ts
}

func (s *testServer) addr() string {
	return s.lis.Addr().String()
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newTestConfig(endpoint string) *config.Config {
	return &config.Config{
		Endpoint:       endpoint,
		InstanceName:   "instance",
		NoSecurity:     true,
		Command:        []string{"/bin/echo", "hello"},
		TotalActions:   3,
		MaxConcurrency: 3,
		RampStart:      3,
		RampStep:       1,
		RampInterval:   time.Second,
		SaltMode:       config.SaltModeEnv,
		Timeout:        time.Minute,
	}
}

func connectClient(t *testing.T, ctx context.Context, cfg *config.Config) *grebclient.Client {
	t.Helper()
	c, err := grebclient.New(ctx, cfg)
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestIntegration_BasicRun(t *testing.T) {
	ts := startFakeREServer(t, "", "")
	cfg := newTestConfig(ts.addr())
	ctx := context.Background()

	c := connectClient(t, ctx, cfg)
	collector := metrics.NewCollector()
	orch := benchmark.NewOrchestrator(cfg, c, collector)

	if err := orch.Run(ctx); err != nil {
		t.Fatalf("Run: %v", err)
	}

	records, events := collector.Snapshot()
	if len(records) != 3 {
		t.Fatalf("expected 3 records, got %d", len(records))
	}
	for i, r := range records {
		if !r.Success {
			t.Errorf("record %d not successful: exit=%d err=%s", i, r.ExitCode, r.Error)
		}
	}
	if len(events) < 1 {
		t.Fatal("expected at least 1 concurrency event")
	}
	if got := ts.exec.executeCalls(); got != 3 {
		t.Errorf("fake received %d Execute calls, want 3", got)
	}
}

func TestIntegration_CollectOutputs(t *testing.T) {
	ts := startFakeREServer(t, "hello stdout", "hello stderr")
	cfg := newTestConfig(ts.addr())
	cfg.PrintOutputs = true
	ctx := context.Background()

	c := connectClient(t, ctx, cfg)
	collector := metrics.NewCollector()
	orch := benchmark.NewOrchestrator(cfg, c, collector)

	if err := orch.Run(ctx); err != nil {
		t.Fatalf("Run: %v", err)
	}

	records, _ := collector.Snapshot()
	for i, r := range records {
		if r.Stdout != "hello stdout" {
			t.Errorf("record %d stdout = %q, want %q", i, r.Stdout, "hello stdout")
		}
		if r.Stderr != "hello stderr" {
			t.Errorf("record %d stderr = %q, want %q", i, r.Stderr, "hello stderr")
		}
	}
}

func TestIntegration_StreamOutputs(t *testing.T) {
	ts := startFakeREServer(t, "streamed out", "streamed err")
	cfg := newTestConfig(ts.addr())
	cfg.StreamOutputs = true
	ctx := context.Background()

	c := connectClient(t, ctx, cfg)
	collector := metrics.NewCollector()
	orch := benchmark.NewOrchestrator(cfg, c, collector)

	if err := orch.Run(ctx); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// StreamOutputs implies collection; verify records have the output.
	records, _ := collector.Snapshot()
	for i, r := range records {
		if r.Stdout != "streamed out" {
			t.Errorf("record %d stdout = %q, want %q", i, r.Stdout, "streamed out")
		}
		if r.Stderr != "streamed err" {
			t.Errorf("record %d stderr = %q, want %q", i, r.Stderr, "streamed err")
		}
	}
	if got := ts.exec.executeCalls(); got != 3 {
		t.Errorf("fake received %d Execute calls, want 3", got)
	}
}

func TestIntegration_JSONOutput(t *testing.T) {
	ts := startFakeREServer(t, "", "")
	cfg := newTestConfig(ts.addr())
	outFile := filepath.Join(t.TempDir(), "report.json")
	cfg.OutputFile = outFile
	ctx := context.Background()

	c := connectClient(t, ctx, cfg)
	collector := metrics.NewCollector()
	orch := benchmark.NewOrchestrator(cfg, c, collector)

	if err := orch.Run(ctx); err != nil {
		t.Fatalf("Run: %v", err)
	}

	reporter := metrics.NewReporter(collector, cfg)
	if err := reporter.WriteJSON(outFile); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}

	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("reading JSON output: %v", err)
	}
	var report map[string]interface{}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("parsing JSON output: %v", err)
	}
	actions, ok := report["actions"].([]interface{})
	if !ok {
		t.Fatalf("JSON report missing 'actions' array")
	}
	if len(actions) != 3 {
		t.Errorf("JSON report has %d actions, want 3", len(actions))
	}
}
