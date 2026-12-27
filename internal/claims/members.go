package claims

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Member is one instance of the repository as people see it.
type Member struct {
	Name   string     `json:"name"`
	Labels []string   `json:"labels"`
	Roles  []string   `json:"roles"`
	Active *time.Time `json:"active"`
	Silent bool       `json:"silent"`
	Tasks  []int      `json:"tasks"`
}

// Text describes the instance in one line.
func (m Member) Text() string {
	parts := []string{"takes no labels"}
	if len(m.Labels) > 0 {
		parts[0] = "takes " + strings.Join(m.Labels, ", ")
	}
	if len(m.Roles) > 0 {
		parts = append(parts, "roles "+strings.Join(m.Roles, ", "))
	}
	if m.Silent {
		since := "it never started"
		if m.Active != nil {
			since = "silent since " + m.Active.UTC().Format("2006-01-02 15:04 MST")
		}
		parts = append(parts, since)
	}
	if len(m.Tasks) > 0 {
		parts = append(parts, "works on "+Numbers(m.Tasks))
	}
	return m.Name + ": " + strings.Join(parts, "; ")
}

// Members lists every instance of the repository by name.
func (v *View) Members(now time.Time) []Member {
	members := []Member{}
	for _, name := range slices.Sorted(maps.Keys(v.Instances)) {
		item := v.Instances[name]
		member := Member{Name: name, Labels: item.Labels, Active: &item.Active, Silent: v.Silent(name, now), Roles: v.held(name), Tasks: v.Owned(name)}
		if member.Labels == nil {
			member.Labels = []string{}
		}
		members = append(members, member)
	}
	return members
}

func (v *View) held(name string) []string {
	return slices.DeleteFunc(slices.Clone(Roles), func(role string) bool { return v.Roles[role] != name })
}

// Owned lists the unfinished tasks of an instance.
func (v *View) Owned(name string) []int {
	owned := []int{}
	for issue, claim := range v.Claims {
		if claim.Owner == name && !claim.Ended {
			owned = append(owned, issue)
		}
	}
	slices.Sort(owned)
	return owned
}

// Vacant lists the roles without a holder that has a record.
func (v *View) Vacant() []string {
	return slices.DeleteFunc(slices.Clone(Roles), func(role string) bool {
		_, ok := v.Instances[v.Roles[role]]
		return ok
	})
}

// Numbers writes issues the way GitHub links them.
func Numbers(issues []int) string {
	var list []string
	for _, issue := range issues {
		list = append(list, fmt.Sprintf("#%d", issue))
	}
	return strings.Join(list, ", ")
}
