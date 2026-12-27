package skills

import (
	"strings"
	"testing"
)

func TestTheRecoverySkillIsEmbedded(t *testing.T) {
	t.Parallel()
	if !strings.HasPrefix(BlockedRecovery, "---\nname: blocked-recovery\n") {
		t.Fatal(BlockedRecovery)
	}
}
