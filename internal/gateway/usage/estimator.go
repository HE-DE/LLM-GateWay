package usage

func EstimateInputTokens(messagesRaw []byte) int {
	return ceilDivMin(len(messagesRaw), 3, 1)
}

func EstimateOutputTokens(text string) int {
	return ceilDivMin(len(text), 3, 0)
}

func ReserveOutputTokens(maxTokens *int, keyMaxOutputTokens int, defaultMax int) int {
	if maxTokens != nil && *maxTokens > 0 {
		return *maxTokens
	}
	if keyMaxOutputTokens > 0 {
		return keyMaxOutputTokens
	}
	if defaultMax > 0 {
		return defaultMax
	}
	return 0
}

func ceilDivMin(value, divisor, min int) int {
	if value <= 0 {
		return min
	}
	result := (value + divisor - 1) / divisor
	if result < min {
		return min
	}
	return result
}
