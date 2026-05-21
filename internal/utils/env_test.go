package utils

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnvFile(t *testing.T) {
	// Create a temporary test file
	tmpDir := t.TempDir()
	envFile := filepath.Join(tmpDir, "test.env")

	// Test various edge cases
	content := `# This is a comment
# Another comment

# Simple key-value
SIMPLE_KEY=simple_value

# Quoted values
QUOTED_DOUBLE="quoted value"
QUOTED_SINGLE='single quoted'

# Value with equals sign
KEY_WITH_EQUALS=value=with=equals

# Whitespace around equals
KEY_WITH_SPACES = value with spaces

# Empty value
EMPTY_VALUE=

# Value with special characters
SPECIAL_CHARS=!@#$%^&*()

# This line has no equals sign and should be skipped
INVALID LINE

# Key with equals in value
AWS_SECRET=abc/def=ghi+jkl
`

	if err := os.WriteFile(envFile, []byte(content), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	// Clear any existing test variables
	testKeys := []string{
		"SIMPLE_KEY",
		"QUOTED_DOUBLE",
		"QUOTED_SINGLE",
		"KEY_WITH_EQUALS",
		"KEY_WITH_SPACES",
		"EMPTY_VALUE",
		"SPECIAL_CHARS",
		"AWS_SECRET",
	}
	for _, key := range testKeys {
		os.Unsetenv(key)
	}

	// Load the env file
	if err := LoadEnvFile(envFile); err != nil {
		t.Fatalf("LoadEnvFile failed: %v", err)
	}

	// Test cases
	tests := []struct {
		key      string
		expected string
	}{
		{"SIMPLE_KEY", "simple_value"},
		{"QUOTED_DOUBLE", "quoted value"},
		{"QUOTED_SINGLE", "single quoted"},
		{"KEY_WITH_EQUALS", "value=with=equals"},
		{"KEY_WITH_SPACES", "value with spaces"},
		{"EMPTY_VALUE", ""},
		{"SPECIAL_CHARS", "!@#$%^&*()"},
		{"AWS_SECRET", "abc/def=ghi+jkl"},
	}

	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			got := os.Getenv(tt.key)
			if got != tt.expected {
				t.Errorf("Expected %s=%q, got %q", tt.key, tt.expected, got)
			}
		})
	}

	// Clean up
	for _, key := range testKeys {
		os.Unsetenv(key)
	}
}

func TestLoadEnvFile_NonExistent(t *testing.T) {
	err := LoadEnvFile("/nonexistent/file/path/test.env")
	if err == nil {
		t.Error("Expected error for non-existent file, got nil")
	}
}

func TestLoadDevEnv_NotFound(t *testing.T) {
	// Change to a temporary directory where dev.env doesn't exist
	tmpDir := t.TempDir()
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}
	defer os.Chdir(oldWd)

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change directory: %v", err)
	}

	err = LoadDevEnv()
	if err == nil {
		t.Error("Expected error when dev.env not found, got nil")
	}
}

func TestUnquoteValue(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{`"quoted"`, "quoted"},
		{`'single'`, "single"},
		{`no quotes`, "no quotes"},
		{`"partial`, `"partial`},
		{`partial"`, `partial"`},
		{`""`, ""},
		{`''`, ""},
		{`"value with = in it"`, "value with = in it"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := unquoteValue(tt.input)
			if got != tt.expected {
				t.Errorf("unquoteValue(%q) = %q, expected %q", tt.input, got, tt.expected)
			}
		})
	}
}
