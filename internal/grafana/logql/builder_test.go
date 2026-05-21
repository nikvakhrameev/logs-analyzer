package logql

import (
	"testing"
)

const testSelector = `{namespace="backend-service"}`

func TestBuild(t *testing.T) {
	tests := []struct {
		name     string
		selector string
		filters  Filters
		want     string
		wantErr  bool
	}{
		{
			name:     "stream selector only",
			selector: testSelector,
			filters:  Filters{},
			want:     `{namespace="backend-service"}`,
		},
		{
			name:     "single line_contains",
			selector: testSelector,
			filters: Filters{
				LineContains: [][]string{{"error"}},
			},
			want: "{namespace=\"backend-service\"} |= `error`",
		},
		{
			name:     "multi-element OR group in line_contains",
			selector: testSelector,
			filters: Filters{
				LineContains: [][]string{{"error", "warning"}},
			},
			want: "{namespace=\"backend-service\"} |~ `error|warning`",
		},
		{
			name:     "multiple AND groups in line_contains",
			selector: testSelector,
			filters: Filters{
				LineContains: [][]string{{"error"}, {"payment_id"}},
			},
			want: "{namespace=\"backend-service\"} |= `error` |= `payment_id`",
		},
		{
			name:     "mixed AND/OR in line_contains",
			selector: testSelector,
			filters: Filters{
				LineContains: [][]string{{"error", "warning"}, {"payment_id"}},
			},
			want: "{namespace=\"backend-service\"} |~ `error|warning` |= `payment_id`",
		},
		{
			name:     "line_not_contains single",
			selector: testSelector,
			filters: Filters{
				LineNotContains: []string{"healthcheck"},
			},
			want: "{namespace=\"backend-service\"} !~ `healthcheck`",
		},
		{
			name:     "line_not_contains multi",
			selector: testSelector,
			filters: Filters{
				LineNotContains: []string{"healthcheck", "metrics"},
			},
			want: "{namespace=\"backend-service\"} !~ `healthcheck|metrics`",
		},
		{
			name:     "line_regex",
			selector: testSelector,
			filters: Filters{
				LineRegex: []string{`payment_id=\d+`},
			},
			want: "{namespace=\"backend-service\"} |~ `payment_id=\\d+`",
		},
		{
			name:     "json fields same name",
			selector: testSelector,
			filters: Filters{
				JSONFields: []JSONField{
					{ParsedFieldName: "level", JSONFieldPath: "level"},
				},
				LabelFilters: []LabelFilter{
					{FieldName: "level", Operator: "=", Value: "error"},
				},
			},
			want: "{namespace=\"backend-service\"} | json level | level = `error`",
		},
		{
			name:     "json fields with path",
			selector: testSelector,
			filters: Filters{
				JSONFields: []JSONField{
					{ParsedFieldName: "pay_id", JSONFieldPath: "data.payment_id"},
				},
				LabelFilters: []LabelFilter{
					{FieldName: "pay_id", Operator: "=", Value: "abc-123"},
				},
			},
			want: "{namespace=\"backend-service\"} | json pay_id=\"data.payment_id\" | pay_id = `abc-123`",
		},
		{
			name:     "numeric label filter",
			selector: testSelector,
			filters: Filters{
				JSONFields: []JSONField{
					{ParsedFieldName: "status_code", JSONFieldPath: "status_code"},
				},
				LabelFilters: []LabelFilter{
					{FieldName: "status_code", Operator: ">=", Value: "400"},
				},
			},
			want: "{namespace=\"backend-service\"} | json status_code | status_code >= 400",
		},
		{
			name:     "full pipeline",
			selector: testSelector,
			filters: Filters{
				LineContains:    [][]string{{"error", "failed"}, {"payment"}},
				LineNotContains: []string{"healthcheck"},
				LineRegex:       []string{`request_id=[a-f0-9-]+`},
				JSONFields: []JSONField{
					{ParsedFieldName: "level", JSONFieldPath: "level"},
				},
				LabelFilters: []LabelFilter{
					{FieldName: "level", Operator: "=", Value: "error"},
				},
			},
			want: "{namespace=\"backend-service\"} |~ `error|failed` |= `payment` !~ `healthcheck` |~ `request_id=[a-f0-9-]+` | json level | level = `error`",
		},
		{
			name:     "empty stream selector",
			selector: "",
			filters:  Filters{},
			wantErr:  true,
		},
		{
			name:     "label filter references unknown field",
			selector: testSelector,
			filters: Filters{
				LabelFilters: []LabelFilter{
					{FieldName: "nonexistent", Operator: "=", Value: "x"},
				},
			},
			wantErr: true,
		},
		{
			name:     "escaping special regex chars in OR group",
			selector: testSelector,
			filters: Filters{
				LineContains: [][]string{{"foo.bar", "baz(1)"}},
			},
			want: "{namespace=\"backend-service\"} |~ `foo\\.bar|baz\\(1\\)`",
		},
		{
			name:     "empty group is skipped",
			selector: testSelector,
			filters: Filters{
				LineContains: [][]string{{}, {"error"}},
			},
			want: "{namespace=\"backend-service\"} |= `error`",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Build(tt.selector, tt.filters)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("Build() =\n  %q\nwant:\n  %q", got, tt.want)
			}
		})
	}
}
