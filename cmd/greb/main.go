package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/gfleury/greb/pkg/benchmark"
	grebclient "github.com/gfleury/greb/pkg/client"
	"github.com/gfleury/greb/pkg/config"
	"github.com/gfleury/greb/pkg/metrics"
)

func main() {
	cfg := config.ParseFlags()
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		flag.Usage()
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Graceful shutdown: stop dispatching new actions, let in-flight finish.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Fprintln(os.Stderr, "\n[greb] Interrupted. Waiting for in-flight actions...")
		cancel()
	}()

	fmt.Fprintf(os.Stderr, "[greb] Connecting to %s (instance: %q)...\n", cfg.Endpoint, cfg.InstanceName)
	reClient, err := grebclient.New(ctx, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to connect: %v\n", err)
		os.Exit(1)
	}
	defer reClient.Close()

	fmt.Fprintf(os.Stderr, "[greb] Running benchmark: %d actions, max concurrency %d, ramp %d+%d every %s\n",
		cfg.TotalActions, cfg.MaxConcurrency, cfg.RampStart, cfg.RampStep, cfg.RampInterval)
	fmt.Fprintf(os.Stderr, "[greb] Command: %v\n", cfg.Command)
	fmt.Fprintf(os.Stderr, "[greb] Salt mode: %s\n", cfg.SaltMode)

	collector := metrics.NewCollector()
	orch := benchmark.NewOrchestrator(cfg, reClient, collector)

	if err := orch.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "Benchmark failed: %v\n", err)
		os.Exit(1)
	}

	reporter := metrics.NewReporter(collector, cfg)
	reporter.PrintSummary(os.Stdout)

	if cfg.OutputFile != "" {
		if err := reporter.WriteJSON(cfg.OutputFile); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to write JSON output: %v\n", err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "[greb] JSON report written to %s\n", cfg.OutputFile)
	}
}
