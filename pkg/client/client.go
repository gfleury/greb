package client

import (
	"context"

	rc "github.com/bazelbuild/remote-apis-sdks/go/pkg/client"
	"github.com/bazelbuild/remote-apis-sdks/go/pkg/command"
	"github.com/bazelbuild/remote-apis-sdks/go/pkg/filemetadata"
	"github.com/bazelbuild/remote-apis-sdks/go/pkg/outerr"
	"github.com/bazelbuild/remote-apis-sdks/go/pkg/rexec"

	"github.com/gfleury/greb/pkg/config"
)

// Executor is the interface for executing remote actions.
type Executor interface {
	ExecuteAction(ctx context.Context, cmd *command.Command) (*command.Result, *command.Metadata)
	Close() error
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
func (c *Client) ExecuteAction(ctx context.Context, cmd *command.Command) (*command.Result, *command.Metadata) {
	opt := &command.ExecutionOptions{
		AcceptCached:    false,
		DoNotCache:      true,
		DownloadOutputs: false,
		DownloadOutErr:  true,
	}
	oe := outerr.NewRecordingOutErr()
	return c.rexecClient.Run(ctx, cmd, opt, oe)
}

// Close closes the underlying gRPC connection.
func (c *Client) Close() error {
	return c.grpcClient.Close()
}
