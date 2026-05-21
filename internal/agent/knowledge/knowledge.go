package knowledge

import (
	"fmt"
	"os"
	"strings"
)

// Load reads the business-knowledge markdown file from disk. The returned
// string is injected verbatim as a cached system block by both agent
// stages. Returns an error if the file is missing or empty.
func Load(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("knowledge: failed to read file %q: %w", path, err)
	}
	content := strings.TrimRight(string(data), " \t\r\n")
	if len(content) == 0 {
		return "", fmt.Errorf("knowledge: file %q is empty", path)
	}
	return content, nil
}
