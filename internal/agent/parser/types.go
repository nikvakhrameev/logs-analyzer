package parser

import (
	"fmt"
	"strings"

	"github.com/nikvakhrameev/logs-analyzer/internal/types"
)

// ParsedRequest is the structured output produced by the Parser after it has
// gathered enough information from the user. It is captured via the
// submit_parsed_request tool and returned by Run.
type ParsedRequest struct {
	UserRequest           string                `json:"user_request"           jsonschema:"required"                                       jsonschema_description:"Raw user input in natural language."`
	RequestClassification RequestClassification `json:"request_classification" jsonschema:"required"                                       jsonschema_description:"Classification of the user request, including its type, confidence score, and a concise goal summary."`
	Entities              []Entity              `json:"entities"               jsonschema:"required"                                       jsonschema_description:"Business entities detected in the user query. Use an empty array if none are mentioned."`
	KnownIdentifiers      []KnownIdentifier     `json:"known_identifiers"      jsonschema:"required"                                       jsonschema_description:"Identifiers extracted from the user query that can be used as anchor points for log search. Use an empty array if none are mentioned."`
	TimeRange             TimeRange             `json:"time_range"             jsonschema:"required"                                       jsonschema_description:"Time constraints for the investigation."`
}

// RequestClassification describes the high-level category and goal of the
// user's log investigation request.
type RequestClassification struct {
	RequestType string `json:"request_type"            jsonschema:"required,enum=error_investigation,enum=root_cause_analysis,enum=data_lookup,enum=entity_lifecycle_trace,enum=unclear" jsonschema_description:"High-level category of the user request used to determine search strategy. Use 'unclear' when the request type cannot be determined with confidence."`
	Confidence  string `json:"confidence" jsonschema:"required"                                                                                          jsonschema_description:"Confidence score (0-1) representing how certain the parser is about the classified request type."`
	ShortName   string `json:"short_name"              jsonschema:"required"                                                                                                              jsonschema_description:"Very short (3-6 words, kebab-case or plain phrase) label for this search session, used as a human-readable session title (e.g. 'failed-payment-ORD-12345', 'api-5xx-spike-yesterday'). Required whenever request_type is not 'unclear'; for 'unclear' provide a best-effort placeholder."`
	GoalSummary string `json:"goal_summary"            jsonschema:"required"                                                                                                              jsonschema_description:"Short natural language summary of what the user is trying to achieve. Provide a best guess even if the goal is unclear."`
}

// Entity is a named business entity extracted from the user's request
// (e.g. a payment, refund, merchant, or user).
type Entity struct {
	EntityName  string `json:"entity_name"  jsonschema:"required"                                       jsonschema_description:"Canonical name of the recognized business entity (must match the Business Logic Knowledge)."`
	MentionText string `json:"mention_text" jsonschema:"required"                                       jsonschema_description:"Exact text fragment from the user input that triggered entity recognition."`
	Confidence  string `json:"confidence"   jsonschema:"required"                   jsonschema_description:"Confidence score (0-1) of the entity recognition."`
	Role        string `json:"role"         jsonschema:"required,enum=primary,enum=secondary,enum=related" jsonschema_description:"Role of the entity in the request context. 'primary' is the main research target; 'secondary' is somehow connected to the primary (e.g. merchant of a payment); 'related' is created from the primary (e.g. refund from a payment)."`
}

// KnownIdentifier is a concrete identifier value already provided by the user
// (e.g. a payment_request_id, transaction_id, or user_id).
type KnownIdentifier struct {
	IdentifierName  string `json:"identifier_name"  jsonschema:"required"                     jsonschema_description:"Canonical name of the identifier (e.g. payment_request_id)."`
	IdentifierValue string `json:"identifier_value" jsonschema:"required"                     jsonschema_description:"Extracted identifier value from the user input."`
	EntityName      string `json:"entity_name"      jsonschema:"required"                     jsonschema_description:"Entity to which this identifier belongs. Must reference an entity_name from the entities array."`
	Confidence      string `json:"confidence"       jsonschema:"required" jsonschema_description:"Confidence score (0-1) of the identifier extraction."`
}

// TimeRange captures the approximate search window extracted from user query.
// Search stage resolves this into precise anchor+direction+duration.
type TimeRange struct {
	Duration   types.DurationTime `json:"duration"   jsonschema:"required,enum=5m,enum=15m,enum=30m,enum=1h,enum=3h,enum=6h,enum=12h,enum=24h,enum=2d,enum=5d,enum=7d,enum=30d,enum=60d,enum=90d" jsonschema_description:"Approximate time window to search. Must be determined from user input — ask the user if no time context was given."`
	Reason     string             `json:"reason"     jsonschema:"required" jsonschema_description:"Why this time window was chosen — what user said about timing (e.g. 'user said problem occurred only today', 'user mentioned it happened last week')."`
	Confidence string             `json:"confidence" jsonschema:"required" jsonschema_description:"Confidence score between 0.0 (guessed) and 1.0 (user stated explicitly). Must be in range 0..1."`
}

func (r ParsedRequest) Validate() error {
	if strings.TrimSpace(r.UserRequest) == "" {
		return fmt.Errorf("user_request: must not be empty")
	}

	if err := r.RequestClassification.validate(); err != nil {
		return fmt.Errorf("request_classification.%w", err)
	}

	entityNames := make(map[string]struct{}, len(r.Entities))
	for i, e := range r.Entities {
		if err := e.validate(); err != nil {
			return fmt.Errorf("entities[%d].%w", i, err)
		}
		if e.EntityName != "" {
			entityNames[e.EntityName] = struct{}{}
		}
	}

	for i, id := range r.KnownIdentifiers {
		if err := id.validate(entityNames); err != nil {
			return fmt.Errorf("known_identifiers[%d].%w", i, err)
		}
	}

	if err := r.TimeRange.validate(); err != nil {
		return fmt.Errorf("time_range.%w", err)
	}

	return nil
}

func (c RequestClassification) validate() error {
	switch c.RequestType {
	case "error_investigation", "root_cause_analysis", "data_lookup", "entity_lifecycle_trace", "unclear":
	case "":
		return fmt.Errorf("request_type: is required")
	default:
		return fmt.Errorf("request_type: %q is invalid (expected one of: error_investigation, root_cause_analysis, data_lookup, entity_lifecycle_trace, unclear)", c.RequestType)
	}
	if strings.TrimSpace(c.GoalSummary) == "" {
		return fmt.Errorf("goal_summary: must not be empty")
	}
	if strings.TrimSpace(c.ShortName) == "" && c.RequestType != "unclear" {
		return fmt.Errorf("short_name: must not be empty when request is classified (request_type != 'unclear')")
	}
	return nil
}

func (e Entity) validate() error {
	if strings.TrimSpace(e.EntityName) == "" {
		return fmt.Errorf("entity_name: must not be empty")
	}
	if strings.TrimSpace(e.MentionText) == "" {
		return fmt.Errorf("mention_text: must not be empty")
	}
	switch e.Role {
	case "primary", "secondary", "related":
	case "":
		return fmt.Errorf("role: is required")
	default:
		return fmt.Errorf("role: %q is invalid (expected one of: primary, secondary, related)", e.Role)
	}
	return nil
}

func (k KnownIdentifier) validate(entityNames map[string]struct{}) error {
	if _, ok := entityNames[k.EntityName]; !ok {
		return fmt.Errorf("entity_name: %q does not reference any entity_name from the entities array", k.EntityName)
	}
	return nil
}

func (t TimeRange) validate() error {
	if err := t.Duration.Validate(); err != nil {
		return fmt.Errorf("duration.%w", err)
	}
	return nil
}
