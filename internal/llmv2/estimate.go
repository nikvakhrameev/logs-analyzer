package llmv2

const CharsPerToken = 4

func EstimateTokens(s string) int {
	return (len(s) + CharsPerToken - 1) / CharsPerToken
}
