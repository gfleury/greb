package client

import (
	"context"
	"io"

	rc "github.com/bazelbuild/remote-apis-sdks/go/pkg/client"
	"github.com/bazelbuild/remote-apis-sdks/go/pkg/command"
	"github.com/bazelbuild/remote-apis-sdks/go/pkg/filemetadata"
	"github.com/bazelbuild/remote-apis-sdks/go/pkg/outerr"
	"github.com/bazelbuild/remote-apis-sdks/go/pkg/rexec"

	"github.com/gfleury/greb/pkg/config"
)

// ExecutionOutput holds the execution result plus captured stdout/stderr.
type ExecutionOutput struct {
	Result   *command.Result
	Metadata *command.Metadata
	Stdout   []byte
	Stderr   []byte
}

// Executor is the interface for executing remote actions.
type Executor interface {
	ExecuteAction(ctx context.Context, cmd *command.Command, collectOutputs bool, streamTo io.Writer) *ExecutionOutput
	Close() error
}

// teeOutErr wraps a RecordingOutErr and an io.Writer, forwarding
// WriteOut/WriteErr to both so output is streamed in real-time while
// still being buffered for later collection.
type teeOutErr struct {
	rec    *outerr.RecordingOutErr
	stream io.Writer
}

func (t *teeOutErr) WriteOut(buf []byte) {
	t.rec.WriteOut(buf)
	t.stream.Write(buf)
}

func (t *teeOutErr) WriteErr(buf []byte) {
	t.rec.WriteErr(buf)
	t.stream.Write(buf)
}

// Client wraps the remote execution SDK client.
type Client struct {
	grpcClient  *rc.Client
	rexecClient *rexec.Client
}

// New creates a new Client from the provided configuration.
func New(ctx context.Context, cfg *config.Config) (*Client, error) {
	params := rc.DialParams{
		Service:            cfg.Endpoint,
		NoSecurity:         cfg.NoSecurity,
		NoAuth:             cfg.NoAuth,
		TLSCACertFile:      cfg.TLSCACert,
		TLSServerName:      cfg.TLSServerName,
		TLSClientAuthCert:  cfg.TLSClientCert,
		TLSClientAuthKey:   cfg.TLSClientKey,
	}

	grpcClient, err := rc.NewClient(ctx, cfg.InstanceName, params)
	if err != nil {
		return nil, err
	}

	return &Client{
		grpcClient: grpcClient,
		rexecClient: &rexec.Client{
			FileMetadataCache: filemetadata.NewNoopCache(),
			GrpcClient:        grpcClient,
		},
	}, nil
}

// ExecuteAction runs a single command and returns the result with metadata.
// When collectOutputs is true, stdout and stderr are captured in the returned ExecutionOutput.
// When streamTo is non-nil, output is additionally written to that writer in real-time.
func (c *Client) ExecuteAction(ctx context.Context, cmd *command.Command, collectOutputs bool, streamTo io.Writer) *ExecutionOutput {
	opt := &command.ExecutionOptions{
		AcceptCached:    false,
		DoNotCache:      true,
		DownloadOutputs: false,
		DownloadOutErr:  true,
	}
	rec := outerr.NewRecordingOutErr()
	var oe outerr.OutErr = rec
	if streamTo != nil {
		oe = &teeOutErr{rec: rec, stream: streamTo}
	}
	result, metadata := c.rexecClient.Run(ctx, cmd, opt, oe)
	out := &ExecutionOutput{
		Result:   result,
		Metadata: metadata,
	}
	if collectOutputs {
		out.Stdout = rec.Stdout()
		out.Stderr = rec.Stderr()
	}
	return out
}

// Close closes the underlying gRPC connection.
func (c *Client) Close() error {
	return c.grpcClient.Close()
}
