package logql

import (
	"fmt"
	"strings"
)

type Filters struct {
	LineContains    [][]string
	LineNotContains []string
	LineRegex       []string
	JSONFields      []JSONField
	LabelFilters    []LabelFilter
}

type JSONField struct {
	ParsedFieldName string
	JSONFieldPath   string
}

type LabelFilter struct {
	FieldName string
	Operator  string
	Value     string
}

func Build(streamSelector string, f Filters) (string, error) {
	if streamSelector == "" {
		return "", fmt.Errorf("stream selector is required")
	}

	jsonFieldNames := make(map[string]bool, len(f.JSONFields))
	for _, jf := range f.JSONFields {
		jsonFieldNames[jf.ParsedFieldName] = true
	}
	for _, lf := range f.LabelFilters {
		if !jsonFieldNames[lf.FieldName] {
			return "", fmt.Errorf("label filter references unknown json field %q", lf.FieldName)
		}
	}

	var b strings.Builder
	b.WriteString(streamSelector)

	for _, group := range f.LineContains {
		if len(group) == 0 {
			continue
		}
		if len(group) == 1 {
			fmt.Fprintf(&b, " |= `%s`", escapeBacktick(group[0]))
		} else {
			escaped := make([]string, len(group))
			for i, v := range group {
				escaped[i] = escapeRegex(v)
			}
			fmt.Fprintf(&b, " |~ `%s`", strings.Join(escaped, "|"))
		}
	}

	if len(f.LineNotContains) > 0 {
		patterns := make([]string, 0, len(f.LineNotContains))
		for _, term := range f.LineNotContains {
			if term == "" {
				continue
			}
			patterns = append(patterns, escapeBacktick(term))
		}
		if len(patterns) > 0 {
			fmt.Fprintf(&b, " !~ `%s`", strings.Join(patterns, "|"))
		}
	}

	for _, pattern := range f.LineRegex {
		fmt.Fprintf(&b, " |~ `%s`", escapeBacktick(pattern))
	}

	for _, jf := range f.JSONFields {
		if jf.ParsedFieldName == jf.JSONFieldPath {
			fmt.Fprintf(&b, " | json %s", jf.ParsedFieldName)
		} else {
			fmt.Fprintf(&b, " | json %s=%q", jf.ParsedFieldName, jf.JSONFieldPath)
		}
	}

	for _, lf := range f.LabelFilters {
		if isNumericOperator(lf.Operator) {
			fmt.Fprintf(&b, " | %s %s %s", lf.FieldName, lf.Operator, lf.Value)
		} else {
			fmt.Fprintf(&b, " | %s %s `%s`", lf.FieldName, lf.Operator, escapeBacktick(lf.Value))
		}
	}

	return b.String(), nil
}

func escapeBacktick(s string) string {
	return strings.ReplaceAll(s, "`", "'")
}

func escapeRegex(s string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`.`, `\.`,
		`*`, `\*`,
		`+`, `\+`,
		`?`, `\?`,
		`(`, `\(`,
		`)`, `\)`,
		`[`, `\[`,
		`]`, `\]`,
		`{`, `\{`,
		`}`, `\}`,
		`^`, `\^`,
		`$`, `\$`,
		`|`, `\|`,
	)
	return replacer.Replace(s)
}

func isNumericOperator(op string) bool {
	switch op {
	case ">", "<", ">=", "<=":
		return true
	}
	return false
}
