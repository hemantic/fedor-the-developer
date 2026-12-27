package claims

import (
	"strings"
	"testing"
	"time"
)

func TestMembers(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	view := &View{
		Instances: map[string]Instance{"b": {Labels: []string{"docs", "ui"}, Active: now.Add(-48 * time.Hour)}, "a": {Active: now}},
		Roles:     map[string]string{RoleGeneral: "a", RoleLanding: "gone"},
		Claims:    map[int]Claim{40: {Owner: "b"}, 12: {Owner: "b"}, 13: {Owner: "b", Ended: true}},
	}
	members := append(view.Members(now), Member{Name: "c", Silent: true})
	var lines []string
	for _, member := range members {
		lines = append(lines, member.Text())
	}
	want := "a: takes no labels; roles general\nb: takes docs, ui; silent since 2026-12-24 12:00 UTC; works on #12, #40\nc: takes no labels; it never started"
	if got := strings.Join(lines, "\n"); got != want {
		t.Fatal(got)
	}
	if vacant := strings.Join(view.Vacant(), " "); vacant != "landing ingress" {
		t.Fatal(vacant)
	}
}
