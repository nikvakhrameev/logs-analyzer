package utils

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LoadEnvFile loads environment variables from a file.
// The file should contain lines in the format KEY=value.
// Empty lines and lines starting with # are skipped.
//
// Parsing rules:
// - Lines starting with # are treated as comments and skipped
// - Empty lines are skipped
// - Lines are split on the first = character
// - Quoted values (both single and double quotes) are unquoted
// - Whitespace around keys and values is trimmed
// - Empty values are allowed
// - Values containing = characters are preserved
// - Existing environment variables are overwritten
func LoadEnvFile(filepath string) error {
	file, err := os.Open(filepath)
	if err != nil {
		return fmt.Errorf("failed to open env file %s: %w", filepath, err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())

		// Skip empty lines
		if line == "" {
			continue
		}

		// Skip comments
		if strings.HasPrefix(line, "#") {
			continue
		}

		// Find the first = character
		idx := strings.Index(line, "=")
		if idx == -1 {
			// Line doesn't contain =, skip it with a warning
			// This allows for more graceful handling of malformed lines
			continue
		}

		key := strings.TrimSpace(line[:idx])
		value := strings.TrimSpace(line[idx+1:])

		// Skip lines with empty keys
		if key == "" {
			continue
		}

		// Unquote values if they are quoted
		value = unquoteValue(value)

		// Set the environment variable
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("failed to set environment variable %s on line %d: %w", key, lineNum, err)
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("error reading env file %s: %w", filepath, err)
	}

	return nil
}

// unquoteValue removes surrounding quotes from a value if present.
// Handles both single quotes and double quotes.
func unquoteValue(value string) string {
	if len(value) >= 2 {
		// Check for double quotes
		if strings.HasPrefix(value, "\"") && strings.HasSuffix(value, "\"") {
			return value[1 : len(value)-1]
		}
		// Check for single quotes
		if strings.HasPrefix(value, "'") && strings.HasSuffix(value, "'") {
			return value[1 : len(value)-1]
		}
	}
	return value
}

// LoadDevEnv loads environment variables from dev.env file.
// It searches for dev.env in the current directory and parent directories
// up to the repository root (.git directory). This allows tests to run from
// subdirectories while preventing searches outside the repository.
//
// Returns an error if the file is not found or cannot be read.
func LoadDevEnv() error {
	// Start from current working directory
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get current working directory: %w", err)
	}

	// Search for dev.env in current and parent directories
	dir := cwd
	for {
		envPath := filepath.Join(dir, "dev.env")

		// Check if file exists
		if _, err := os.Stat(envPath); err == nil {
			// File found, try to load it
			return LoadEnvFile(envPath)
		}

		// Check if we're at repository root (directory containing .git)
		gitPath := filepath.Join(dir, ".git")
		if _, err := os.Stat(gitPath); err == nil {
			// We're at the repository root, stop here
			return fmt.Errorf("dev.env not found in repository (searched up to %s)", dir)
		}

		// Move to parent directory
		parent := filepath.Dir(dir)

		// Stop if we've reached the filesystem root
		if parent == dir {
			return fmt.Errorf("dev.env not found in %s or any parent directory", cwd)
		}

		dir = parent
	}
}
