package utils

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLoadDevEnv_FromProjectRoot loads dev.env from the actual project root
// and verifies a representative variable was populated.
func TestLoadDevEnv_FromProjectRoot(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}
	defer os.Chdir(oldWd)

	projectRoot := filepath.Join(oldWd, "..", "..")
	devEnvPath := filepath.Join(projectRoot, "dev.env")
	if _, err := os.Stat(devEnvPath); os.IsNotExist(err) {
		t.Skip("dev.env not found in project root, skipping integration test")
	}

	if err := os.Chdir(projectRoot); err != nil {
		t.Fatalf("Failed to change to project root: %v", err)
	}

	probe := "LOGS_ANALYZER_GRAFANA_BASE_URL"
	os.Unsetenv(probe)
	defer os.Unsetenv(probe)

	if err := LoadDevEnv(); err != nil {
		t.Fatalf("Failed to load dev.env: %v", err)
	}

	if got := os.Getenv(probe); got == "" {
		t.Errorf("Expected %s to be set after LoadDevEnv", probe)
	}
}

// TestLoadDevEnv_FromSubdirectory verifies that LoadDevEnv walks up directories
// to find dev.env when invoked from a nested path.
func TestLoadDevEnv_FromSubdirectory(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}
	defer os.Chdir(oldWd)

	projectRoot := filepath.Join(oldWd, "..", "..")
	devEnvPath := filepath.Join(projectRoot, "dev.env")
	if _, err := os.Stat(devEnvPath); os.IsNotExist(err) {
		t.Skip("dev.env not found in project root, skipping integration test")
	}

	// Walk into a known-existing nested directory.
	nested := filepath.Join(projectRoot, "internal", "utils")
	if err := os.Chdir(nested); err != nil {
		t.Fatalf("Failed to change to nested directory: %v", err)
	}

	probe := "LOGS_ANALYZER_GRAFANA_BASE_URL"
	os.Unsetenv(probe)
	defer os.Unsetenv(probe)

	if err := LoadDevEnv(); err != nil {
		t.Fatalf("Failed to load dev.env from subdirectory: %v", err)
	}

	if got := os.Getenv(probe); got == "" {
		t.Errorf("Expected %s to be set after LoadDevEnv from subdirectory", probe)
	}
}
