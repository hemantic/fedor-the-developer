package loop

import (
	"strings"
	"testing"
)

func TestApprovedTextExcerpt(t *testing.T) {
	t.Parallel()
	short := strings.Repeat("a", 100)
	if got := approvedTextExcerpt(12, short); got != short {
		t.Fatalf("short body kept: len=%d", len(got))
	}
	long := strings.Repeat("b", approvedTextMax+50)
	got := approvedTextExcerpt(99, long)
	if !strings.HasPrefix(got, long[:approvedTextMax]) {
		t.Fatal("prefix missing")
	}
	if !strings.Contains(got, "gh issue view 99") {
		t.Fatal("pointer missing")
	}
	if strings.TrimSpace(approvedTextExcerpt(1, "  ")) != "" {
		t.Fatal("blank trimmed")
	}
}