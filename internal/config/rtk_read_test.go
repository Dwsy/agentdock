package config

import (
	"testing"

	"github.com/uvwt/agentdock/internal/rtk"
)

func TestFromEnvRTKReadDefaultsToDisabled(t *testing.T) {
	t.Setenv("AGENTDOCK_RTK_READ_ENABLED", "")
	t.Setenv("AGENTDOCK_RTK_READ_LEVEL", "")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RTKReadEnabled {
		t.Fatal("RTKReadEnabled default = true, want false")
	}
	if cfg.RTKReadLevel != rtk.DefaultReadLevel {
		t.Fatalf("RTKReadLevel = %q, want %q", cfg.RTKReadLevel, rtk.DefaultReadLevel)
	}
}

func TestFromEnvRTKReadEnabled(t *testing.T) {
	t.Setenv("AGENTDOCK_RTK_READ_ENABLED", "true")
	t.Setenv("AGENTDOCK_RTK_READ_LEVEL", "aggressive")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.RTKReadEnabled {
		t.Fatal("RTKReadEnabled = false, want true")
	}
	if cfg.RTKReadLevel != rtk.ReadLevelAggressive {
		t.Fatalf("RTKReadLevel = %q, want %q", cfg.RTKReadLevel, rtk.ReadLevelAggressive)
	}
}

func TestFromEnvRTKReadLevelRejectsUnknownValue(t *testing.T) {
	t.Setenv("AGENTDOCK_RTK_READ_LEVEL", "ultra")
	if _, err := FromEnv(); err == nil {
		t.Fatal("FromEnv accepted an unknown rtk read level, want error")
	}
}
