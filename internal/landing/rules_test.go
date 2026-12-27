package landing

import (
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/config"
)

func TestGateUpdate(t *testing.T) {
	t.Parallel()
	ship := config.Ship{DependencyFiles: []string{"go.mod", "go.sum", "web/package-lock.json"}}
	files := []string{"go.mod", "go.sum", "web/package-lock.json", "main.go"}
	if got := strings.Join(GateUpdate(ship, files), "\n"); got != "`main.go` is not a dependency file" {
		t.Fatal(got)
	}
	ship.DependabotLockfileOnly = true
	if got := strings.Join(GateUpdate(ship, files), "\n"); got != "`go.mod` is not a lock file\n`main.go` is not a dependency file" {
		t.Fatal(got)
	}
}
