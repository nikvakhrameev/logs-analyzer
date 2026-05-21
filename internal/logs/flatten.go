package logs

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// flattenJSON recursively flattens a nested map into dot-notation keys with string values.
// For fields where the value is sometimes null and sometimes a nested object,
// the null entries get the parent key with value "null", while object entries
// produce dotted child keys — both coexist in the result.
func flattenJSON(data map[string]any, prefix string) map[string]string {
	result := make(map[string]string)
	flattenInto(data, prefix, result)
	return result
}

func flattenInto(data map[string]any, prefix string, result map[string]string) {
	for k, v := range data {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}

		switch val := v.(type) {
		case nil:
			result[key] = "null"
		case map[string]any:
			flattenInto(val, key, result)
		case []any:
			b, err := json.Marshal(val)
			if err != nil {
				result[key] = fmt.Sprintf("%v", val)
			} else {
				result[key] = string(b)
			}
		case json.Number:
			result[key] = val.String()
		case string:
			result[key] = val
		case bool:
			if val {
				result[key] = "true"
			} else {
				result[key] = "false"
			}
		case float64:
			result[key] = fmt.Sprintf("%v", val)
		default:
			result[key] = fmt.Sprintf("%v", val)
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func fieldKeySet(fields map[string]string) string {
	keys := sortedKeys(fields)
	return strings.Join(keys, ",")
}
