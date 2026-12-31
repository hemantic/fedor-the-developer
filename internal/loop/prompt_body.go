package loop

import (
	"fmt"
	"strings"
)

// approvedTextMax is how much of a GitHub issue body is inlined into harness
// prompts. Fresh side sessions skip it; primary, review, and task.md still do.
// Carry-heavy intake issues otherwise repeat megabytes across sessions.
const approvedTextMax = 2048

// approvedTextExcerpt returns body for prompts, capped with a pointer to the issue.
func approvedTextExcerpt(issue int, body string) string {
	text := strings.TrimSpace(body)
	if text == "" {
		return ""
	}
	if len(text) <= approvedTextMax {
		return text
	}
	return fmt.Sprintf(
		"%s\n\n… (issue text truncated at %d characters; run `gh issue view %d` for the full text.)",
		text[:approvedTextMax],
		approvedTextMax,
		issue,
	)
}