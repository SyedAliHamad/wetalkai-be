package llm

import (
	"fmt"
	"strings"
	"time"
)

// PromptBuilder composes the final prompt to send to the LLM. It accepts:
// - session context (profile info)
// - retrieved memories (top-k strings)
// - the immediate user input
// It also supports simple token/character budgeting to avoid sending overly large prompts.
type PromptBuilder struct {
	SystemTemplate string // system-level instructions (role of the assistant)
	MemoryIntro    string // short header before memory snippets
	MaxChars       int    // character budget approximate (fallback when tokenizer not available)
	RecentTurns    int    // how many recent dialogue turns to include if available
}

// NewPromptBuilder returns a builder with sensible defaults.
func NewPromptBuilder(systemTpl string) *PromptBuilder {
	return &PromptBuilder{
		SystemTemplate: systemTpl,
		MemoryIntro:    "Relevant customer history:",
		MaxChars:       6000, // conservative character budget
		RecentTurns:    6,
	}
}

// BuildPrompt constructs the prompt string given session, memory, and user input.
// This is provider-agnostic and avoids tokenizers; for production you may replace the budgeting with token counts.
func (pb *PromptBuilder) BuildPrompt(sess SessionContext, memories []string, userInput string) string {
	var sb strings.Builder
	// 1. System instruction
	if pb.SystemTemplate != "" {
		sb.WriteString(pb.SystemTemplate)
		if !strings.HasSuffix(pb.SystemTemplate, "\n\n") {
			sb.WriteString("\n\n")
		}
	}

	// 2. Inject profile summary (concise)
	if sess.Profile != nil {
		sb.WriteString("Customer profile:\n")
		// Only include high-value fields (name, email, vip, last_order)
		if n, ok := sess.Profile["name"].(string); ok && n != "" {
			sb.WriteString(fmt.Sprintf("- name: %s\n", n))
		}
		if e, ok := sess.Profile["email"].(string); ok && e != "" {
			sb.WriteString(fmt.Sprintf("- email: %s\n", e))
		}
		if vip, ok := sess.Profile["vip"].(bool); ok && vip {
			sb.WriteString("- vip: true\n")
		}
		// include last_order if present
		if lo, ok := sess.Profile["last_order"].(string); ok && lo != "" {
			sb.WriteString(fmt.Sprintf("- last_order: %s\n", lo))
		}
		sb.WriteString("\n")
	}

	// 3. Memory snippets (top-K)
	if len(memories) > 0 {
		sb.WriteString(pb.MemoryIntro + "\n")
		for i, m := range memories {
			sb.WriteString(fmt.Sprintf("%d. %s\n", i+1, sanitizeMemory(m)))
		}
		sb.WriteString("\n")
	}

	// 4. Recent turns placeholder (in real usage, pass recent transcript turns)
	// For now we assume userInput includes any recent turn context needed.
	sb.WriteString("Conversation:\n")
	sb.WriteString("User: " + truncate(userInput, 2000) + "\n")
	sb.WriteString("\nAssistant:") // model will fill

	// 5. Ensure prompt is within MaxChars by truncating memory or profile sections first.
	prompt := sb.String()
	if len(prompt) > pb.MaxChars {
		// Strategy: trim memories first, then profile
		prompt = pb.truncatePrompt(prompt, pb.MaxChars)
	}

	// 6. Append timestamp for freshness (helps some models)
	prompt = fmt.Sprintf("%s\n\n[context-generated-at=%s]", prompt, time.Now().UTC().Format(time.RFC3339))

	return prompt
}

// BuildFollowUpWithToolResult composes a follow-up prompt that includes the original prompt,
// the LLM's initial text, the tool call info, and the tool result.
func (pb *PromptBuilder) BuildFollowUpWithToolResult(sess SessionContext, originalPrompt, llmText string, tc *ToolCall, toolResult map[string]interface{}) string {
	var sb strings.Builder
	// system template first
	if pb.SystemTemplate != "" {
		sb.WriteString(pb.SystemTemplate)
		if !strings.HasSuffix(pb.SystemTemplate, "\n\n") {
			sb.WriteString("\n\n")
		}
	}
	sb.WriteString("Context: The LLM requested a tool action and received the following tool result. " +
		"Please produce a concise, customer-friendly response that explains the result and next steps.\n\n")

	sb.WriteString("OriginalAssistantDraft:\n")
	sb.WriteString(llmText + "\n\n")

	sb.WriteString("ToolAction:\n")
	sb.WriteString(fmt.Sprintf("- name: %s\n", tc.Name))
	sb.WriteString("- payload:\n")
	for k, v := range tc.Payload {
		sb.WriteString(fmt.Sprintf("  - %s: %v\n", k, v))
	}
	sb.WriteString("\nToolResult:\n")
	// simple formatting of toolResult
	for k, v := range toolResult {
		sb.WriteString(fmt.Sprintf("- %s: %v\n", k, v))
	}

	sb.WriteString("\nAssistant:")
	combined := sb.String()
	if len(combined) > pb.MaxChars {
		combined = pb.truncatePrompt(combined, pb.MaxChars)
	}
	return combined
}

// sanitizeMemory shortens and strips potentially noisy content from memory snippets.
func sanitizeMemory(s string) string {
	// Remove excessive newlines and trim
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	return truncate(s, 1000)
}

func truncate(s string, max int) string {
	if max <= 0 {
		return s
	}
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

// truncatePrompt implements a simple strategy to reduce prompt size by removing lower priority sections.
// This does a naive chop; for production, prefer token-aware truncation.
func (pb *PromptBuilder) truncatePrompt(prompt string, max int) string {
	if len(prompt) <= max {
		return prompt
	}
	// Remove memory section if present
	idx := strings.Index(prompt, pb.MemoryIntro)
	if idx != -1 {
		// keep everything before memory intro and then trim
		before := prompt[:idx]
		after := prompt[idx+len(pb.MemoryIntro):]
		// keep small slice of memory
		if len(after) > 400 {
			after = after[:400] + "..."
		}
		candidate := before + pb.MemoryIntro + after
		if len(candidate) <= max {
			return candidate
		}
	}

	// As a last resort, truncate from the end
	return prompt[:max-3] + "..."
}
