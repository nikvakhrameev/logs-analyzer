package parser

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// StdinUserIO reads questions from os.Stdin (via a pre-built scanner) and
// writes them to an arbitrary io.Writer so callers can redirect output in
// tests or CLIs.
type StdinUserIO struct {
	scanner *bufio.Scanner
	out     io.Writer
}

// NewStdinUserIO creates a StdinUserIO that prints to out and reads lines via
// scanner. scanner must already be initialised (e.g. bufio.NewScanner(os.Stdin)).
func NewStdinUserIO(scanner *bufio.Scanner, out io.Writer) *StdinUserIO {
	return &StdinUserIO{scanner: scanner, out: out}
}

// Ask prints question to the configured writer, then reads one line from the
// scanner and returns it trimmed of surrounding whitespace.
func (s *StdinUserIO) Ask(question string) string {
	fmt.Fprintln(s.out, question)
	if s.scanner.Scan() {
		return strings.TrimSpace(s.scanner.Text())
	}
	return ""
}
