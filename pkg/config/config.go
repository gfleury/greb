package config

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

// SaltMode determines how cache busting is performed.
type SaltMode string

const (
	SaltModeEnv  SaltMode = "env"
	SaltModeFile SaltMode = "file"
	SaltModeBoth SaltMode = "both"
)

// Config holds all benchmark configuration.
type Config struct {
	// Connection
	Endpoint      string
	InstanceName  string
	NoSecurity    bool
	NoAuth        bool
	TLSCACert     string
	TLSServerName string
	TLSClientCert string
	TLSClientKey  string

	// Action
	Command  []string
	InputDir string
	Platform map[string]string
	Timeout  time.Duration

	// Benchmark
	TotalActions   int
	MaxConcurrency int
	RampStart      int
	RampStep       int
	RampInterval   time.Duration

	// Cache busting
	SaltMode SaltMode

	// Output collection
	CollectOutputs bool
	PrintOutputs   bool
	StreamOutputs  bool
	OutputFiles    []string
	OutputDirs     []string
	BrowserURL     string

	// Output
	OutputFile string
	Verbose    bool
}

// ParseFlags parses CLI flags and returns a Config.
func ParseFlags() *Config {
	cfg := &Config{
		Platform: make(map[string]string),
	}

	var commandStr string
	var platformStr string
	var saltMode string
	var outputFilesStr string
	var outputDirsStr string

	flag.StringVar(&cfg.Endpoint, "endpoint", "", "gRPC endpoint (e.g. localhost:8980)")
	flag.StringVar(&cfg.InstanceName, "instance-name", "", "RE API instance name")
	flag.BoolVar(&cfg.NoSecurity, "no-security", false, "Disable TLS")
	flag.BoolVar(&cfg.NoAuth, "no-auth", false, "TLS without authentication")
	flag.StringVar(&cfg.TLSCACert, "tls-ca-cert", "", "TLS CA certificate file")
	flag.StringVar(&cfg.TLSServerName, "tls-server-name", "", "Override TLS server name")
	flag.StringVar(&cfg.TLSClientCert, "tls-client-cert", "", "mTLS client certificate file")
	flag.StringVar(&cfg.TLSClientKey, "tls-client-key", "", "mTLS client key file")

	flag.StringVar(&commandStr, "command", "", "Command to execute (comma-separated, e.g. /bin/bash,-c,echo hello)")
	flag.StringVar(&cfg.InputDir, "input-dir", "", "Local directory to ship as input root")
	flag.StringVar(&platformStr, "platform", "", "Platform properties (key=value,key=value)")
	flag.DurationVar(&cfg.Timeout, "action-timeout", 10*time.Minute, "Per-action timeout")

	flag.IntVar(&cfg.TotalActions, "total-actions", 0, "Total number of actions to run")
	flag.IntVar(&cfg.MaxConcurrency, "max-concurrency", 50, "Maximum concurrent workers")
	flag.IntVar(&cfg.RampStart, "ramp-start", 1, "Initial number of concurrent workers")
	flag.IntVar(&cfg.RampStep, "ramp-step", 1, "Workers to add each ramp interval")
	flag.DurationVar(&cfg.RampInterval, "ramp-interval", 10*time.Second, "Time between ramp-up steps")

	flag.StringVar(&saltMode, "salt-mode", "env", "Cache busting mode: env, file, or both")

	flag.BoolVar(&cfg.CollectOutputs, "collect-outputs", false, "Capture stdout/stderr and output file digest metadata in ActionRecord and JSON report")
	flag.BoolVar(&cfg.PrintOutputs, "print-outputs", false, "Print each action's stdout/stderr to the terminal as actions complete")
	flag.BoolVar(&cfg.StreamOutputs, "stream-outputs", false, "Stream each action's stdout/stderr to the terminal in real-time as execution progresses")
	flag.StringVar(&outputFilesStr, "output-files", "", "Comma-separated output file paths to declare on the action")
	flag.StringVar(&outputDirsStr, "output-dirs", "", "Comma-separated output directory paths to declare on the action")
	flag.StringVar(&cfg.BrowserURL, "browser-url", "", "Buildbarn Browser base URL for digest links (e.g. http://browser.example.com)")

	flag.StringVar(&cfg.OutputFile, "output", "", "Path for JSON output file")
	flag.BoolVar(&cfg.Verbose, "verbose", false, "Enable verbose per-action logging")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: greb [flags]\n\n")
		fmt.Fprintf(os.Stderr, "greb - gfleury's remote execution benchmark\n\n")
		fmt.Fprintf(os.Stderr, "Stress-test a remote execution cluster (Buildbarn) by submitting\n")
		fmt.Fprintf(os.Stderr, "salted actions with ramp-up concurrency.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nExample:\n")
		fmt.Fprintf(os.Stderr, "  greb --endpoint localhost:8980 --no-security \\\n")
		fmt.Fprintf(os.Stderr, "       --command \"/bin/bash,-c,echo hello\" \\\n")
		fmt.Fprintf(os.Stderr, "       --input-dir ./inputs --total-actions 100 \\\n")
		fmt.Fprintf(os.Stderr, "       --max-concurrency 20 --ramp-start 2 --ramp-step 2 \\\n")
		fmt.Fprintf(os.Stderr, "       --ramp-interval 5s --salt-mode env --output results.json\n")
	}

	flag.Parse()

	if commandStr != "" {
		cfg.Command = strings.Split(commandStr, ",")
	}

	if platformStr != "" {
		for _, pair := range strings.Split(platformStr, ",") {
			parts := strings.SplitN(pair, "=", 2)
			if len(parts) == 2 {
				cfg.Platform[parts[0]] = parts[1]
			}
		}
	}

	cfg.SaltMode = SaltMode(saltMode)

	if outputFilesStr != "" {
		cfg.OutputFiles = strings.Split(outputFilesStr, ",")
	}
	if outputDirsStr != "" {
		cfg.OutputDirs = strings.Split(outputDirsStr, ",")
	}

	return cfg
}

// Validate checks that the configuration is valid.
func (c *Config) Validate() error {
	if c.Endpoint == "" {
		return fmt.Errorf("--endpoint is required")
	}
	if len(c.Command) == 0 {
		return fmt.Errorf("--command is required")
	}
	if c.TotalActions <= 0 {
		return fmt.Errorf("--total-actions must be > 0")
	}
	if c.RampStart <= 0 {
		return fmt.Errorf("--ramp-start must be > 0")
	}
	if c.MaxConcurrency < c.RampStart {
		return fmt.Errorf("--max-concurrency (%d) must be >= --ramp-start (%d)", c.MaxConcurrency, c.RampStart)
	}
	if c.RampStep <= 0 {
		return fmt.Errorf("--ramp-step must be > 0")
	}
	if c.RampInterval <= 0 {
		return fmt.Errorf("--ramp-interval must be > 0")
	}
	if c.SaltMode != SaltModeEnv && c.SaltMode != SaltModeFile && c.SaltMode != SaltModeBoth {
		return fmt.Errorf("--salt-mode must be one of: env, file, both")
	}
	if c.InputDir != "" {
		info, err := os.Stat(c.InputDir)
		if err != nil {
			return fmt.Errorf("--input-dir %q: %w", c.InputDir, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("--input-dir %q is not a directory", c.InputDir)
		}
	}
	return nil
}
