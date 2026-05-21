package search

import "github.com/nikvakhrameev/logs-analyzer/internal/grafana/logql"

// FiltersToLogQL converts StepFilters into the logql.Filters type used by the
// LogQL builder.
func FiltersToLogQL(sf StepFilters) logql.Filters {
	f := logql.Filters{
		LineContains:    sf.LineContains,
		LineNotContains: sf.LineNotContains,
		LineRegex:       sf.LineRegex,
	}

	for _, lf := range sf.LabelFilters {
		f.JSONFields = append(f.JSONFields, logql.JSONField{
			ParsedFieldName: lf.ParsedFieldName,
			JSONFieldPath:   lf.JSONFieldPath,
		})
		f.LabelFilters = append(f.LabelFilters, logql.LabelFilter{
			FieldName: lf.ParsedFieldName,
			Operator:  lf.Operator,
			Value:     lf.Value,
		})
	}

	return f
}
