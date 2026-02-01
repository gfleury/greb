package config

import (
	"strings"
	"testing"
	"time"
)

// validConfig returns a minimal Config that passes Validate().
func validConfig() *Config {
	return &Config{
		Endpoint:       "localhost:8980",
		Command:        []string{"/bin/echo", "hello"},
		TotalActions:   1,
		MaxConcurrency: 10,
		RampStart:      1,
		RampStep:       1,
		RampInterval:   10 * time.Second,
		SaltMode:       SaltModeEnv,
	}
}

func TestValidate_Valid(t *testing.T) {
	if err := validConfig().Validate(); err != nil {
		t.Errorf("expected no error, got: %v", err)
	}
}

func TestValidate_Errors(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(c *Config)
		wantErr string
	}{
		{
			name:    "missing endpoint",
			mutate:  func(c *Config) { c.Endpoint = "" },
			wantErr: "--endpoint is required",
		},
		{
			name:    "missing command",
			mutate:  func(c *Config) { c.Command = nil },
			wantErr: "--command is required",
		},
		{
			name:    "total actions zero",
			mutate:  func(c *Config) { c.TotalActions = 0 },
			wantErr: "--total-actions must be > 0",
		},
		{
			name:    "total actions negative",
			mutate:  func(c *Config) { c.TotalActions = -1 },
			wantErr: "--total-actions must be > 0",
		},
		{
			name:    "ramp start zero",
			mutate:  func(c *Config) { c.RampStart = 0 },
			wantErr: "--ramp-start must be > 0",
		},
		{
			name:    "max concurrency less than ramp start",
			mutate:  func(c *Config) { c.MaxConcurrency = 2; c.RampStart = 5 },
			wantErr: "--max-concurrency (2) must be >= --ramp-start (5)",
		},
		{
			name:    "ramp step zero",
			mutate:  func(c *Config) { c.RampStep = 0 },
			wantErr: "--ramp-step must be > 0",
		},
		{
			name:    "ramp interval zero",
			mutate:  func(c *Config) { c.RampInterval = 0 },
			wantErr: "--ramp-interval must be > 0",
		},
		{
			name:    "invalid salt mode",
			mutate:  func(c *Config) { c.SaltMode = "invalid" },
			wantErr: "--salt-mode must be one of",
		},
		{
			name:    "input dir does not exist",
			mutate:  func(c *Config) { c.InputDir = "/nonexistent/path/that/should/not/exist" },
			wantErr: "--input-dir",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validConfig()
			tt.mutate(cfg)
			err := cfg.Validate()
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tt.wantErr)
			}
		})
	}
}
