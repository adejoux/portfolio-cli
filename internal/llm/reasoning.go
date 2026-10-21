package llm

import (
	"strings"
	"unicode/utf8"
)

const maxVisibleReasoningBytes = 32 * 1024

// splitInlineReasoning supports OpenAI-compatible backends that include Qwen
// <think>...</think> blocks in content instead of reasoning_content.
// Partial opening/closing tags are held until the next SSE delta arrives.
func splitInlineReasoning(raw string) (answer, reasoning string, unfinished bool) {
	trimmed := strings.TrimLeft(raw, " \t\r\n")
	if trimmed == "" {
		return "", "", false
	}
	if strings.HasPrefix("<think>", trimmed) {
		return "", "", true
	}
	if !strings.HasPrefix(trimmed, "<think>") {
		return raw, "", false
	}
	body := strings.TrimPrefix(trimmed, "<think>")
	end := strings.Index(body, "</think>")
	if end < 0 {
		return "", body, true
	}
	return body[end+len("</think>"):], body[:end], false
}

// reasoningTail keeps only the most recent reasoning in memory and preserves
// UTF-8 boundaries. Reasoning is never included in the generated proposal.
func reasoningTail(value string) string {
	if len(value) <= maxVisibleReasoningBytes {
		return value
	}
	value = value[len(value)-maxVisibleReasoningBytes:]
	for len(value) > 0 && !utf8.RuneStart(value[0]) {
		value = value[1:]
	}
	return value
}
