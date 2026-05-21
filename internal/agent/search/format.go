package search

import (
	"fmt"
	"strings"
	"time"

	"github.com/nikvakhrameev/logs-analyzer/internal/agent/parser"
)

// FormatParsedRequest renders a ParsedRequest as an "Investigation Brief" text
// block that is fed to the searcher LLM as the initial user message.
func FormatParsedRequest(p *parser.ParsedRequest, now time.Time) string {
	var b strings.Builder

	b.WriteString("# Investigation Brief\n\n")
	fmt.Fprintf(&b, "Current time (UTC): %s\n\n", now.UTC().Format(time.RFC3339))

	b.WriteString("## Request\n")
	fmt.Fprintf(&b, "Name: %s\n", p.RequestClassification.ShortName)
	fmt.Fprintf(&b, "Type: %s (confidence: %v)\n",
		p.RequestClassification.RequestType,
		p.RequestClassification.Confidence)
	fmt.Fprintf(&b, "Goal: %s\n", p.RequestClassification.GoalSummary)
	fmt.Fprintf(&b, "User query: %s\n", p.UserRequest)

	if len(p.Entities) > 0 {
		b.WriteString("\n## Entities\n")
		for _, e := range p.Entities {
			fmt.Fprintf(&b, "- %s (role: %s, confidence: %v)", e.EntityName, e.Role, e.Confidence)
			if e.MentionText != "" && e.MentionText != e.EntityName {
				fmt.Fprintf(&b, " — mentioned as %q", e.MentionText)
			}
			b.WriteByte('\n')
		}
	}

	if len(p.KnownIdentifiers) > 0 {
		b.WriteString("\n## Known Identifiers\n")
		for _, id := range p.KnownIdentifiers {
			fmt.Fprintf(&b, "- %s = %s", id.IdentifierName, id.IdentifierValue)
			if id.EntityName != "" {
				fmt.Fprintf(&b, " (entity: %s)", id.EntityName)
			}
			fmt.Fprintf(&b, " (confidence: %v)\n", id.Confidence)
		}
	}

	b.WriteString("\n## Time Range\n")
	fmt.Fprintf(&b, "Duration: %s\n", p.TimeRange.Duration)
	fmt.Fprintf(&b, "Reason: %s\n", p.TimeRange.Reason)
	fmt.Fprintf(&b, "Confidence: %s\n", p.TimeRange.Confidence)

	return b.String()
}
