package access

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// Permission is the GitHub repository permission of one user.
type Permission string

const (
	// PermissionNone is no access.
	PermissionNone Permission = "none"
	// PermissionRead is pull access. A public repository reports this for a stranger.
	PermissionRead Permission = "read"
	// PermissionTriage can set labels and still has no write access.
	PermissionTriage Permission = "triage"
	// PermissionWrite is push access.
	PermissionWrite Permission = "write"
	// PermissionMaintain is maintain access.
	PermissionMaintain Permission = "maintain"
	// PermissionAdmin is admin access.
	PermissionAdmin Permission = "admin"
)

// Answer is one access check. Known is false when GitHub did not answer.
type Answer struct {
	User       string
	Permission Permission
	Write      bool
	Known      bool
	At         time.Time
}

// Cache keeps the last GitHub answer for each user.
type Cache struct {
	mu    sync.Mutex
	items map[string]Answer
}

// NewCache returns an empty access cache.
func NewCache() *Cache {
	return &Cache{items: map[string]Answer{}}
}

// HasWrite reports whether permission is write, maintain, or admin.
func HasWrite(permission Permission) bool {
	switch permission {
	case PermissionWrite, PermissionMaintain, PermissionAdmin:
		return true
	case PermissionNone, PermissionRead, PermissionTriage:
		return false
	default:
		return false
	}
}

// Check asks GitHub, or reuses the cache within ttl. When GitHub does not
// answer, Known is false and the command waits.
func Check(ctx context.Context, runner proc.Runner, gh, owner, repo, user string, cache *Cache, ttl time.Duration, now time.Time) Answer {
	if cached, ok := cachedAnswer(cache, user, ttl, now); ok {
		return cached
	}
	answer := ask(ctx, runner, gh, owner, repo, user, now)
	if answer.Known && cache != nil {
		cache.store(user, answer)
	}
	return answer
}

func cachedAnswer(cache *Cache, user string, ttl time.Duration, now time.Time) (Answer, bool) {
	if cache == nil {
		return Answer{}, false
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	item, ok := cache.items[user]
	if !ok || !item.Known {
		return Answer{}, false
	}
	if ttl > 0 && now.Sub(item.At) > ttl {
		return Answer{}, false
	}
	return item, true
}

func (c *Cache) store(user string, answer Answer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = map[string]Answer{}
	}
	c.items[user] = answer
}

func ask(ctx context.Context, runner proc.Runner, gh, owner, repo, user string, now time.Time) Answer {
	unknown := Answer{User: user, At: now}
	if runner == nil || strings.TrimSpace(user) == "" {
		return unknown
	}
	path := fmt.Sprintf("repos/%s/%s/collaborators/%s/permission", owner, repo, user)
	result, err := runner.Run(ctx, "", gh, "api", path)
	if err != nil {
		if strings.Contains(err.Error(), "HTTP 404") {
			return Answer{User: user, Permission: PermissionNone, Known: true, At: now}
		}
		return unknown
	}
	permission, ok := parsePermission(result.Stdout)
	if !ok {
		return unknown
	}
	return Answer{
		User:       user,
		Permission: permission,
		Write:      HasWrite(permission),
		Known:      true,
		At:         now,
	}
}

type permissionJSON struct {
	Permission string `json:"permission"`
	RoleName   string `json:"role_name"`
}

func parsePermission(body string) (Permission, bool) {
	var raw permissionJSON
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return "", false
	}
	name := raw.Permission
	if name == "" {
		name = raw.RoleName
	}
	permission := Permission(name)
	switch permission {
	case PermissionNone, PermissionRead, PermissionTriage, PermissionWrite, PermissionMaintain, PermissionAdmin:
		return permission, true
	default:
		return "", false
	}
}

// LastLabeling returns the event that set label last, or an empty one when the
// label does not stand.
func LastLabeling(events []Event, label string) Event {
	var set Event
	for _, event := range events {
		if event.Label != label {
			continue
		}
		switch event.Kind {
		case "labeled":
			set = event
		case "unlabeled":
			if set.Actor == event.Actor {
				set = Event{}
			}
		}
	}
	return set
}

// LastLabelRemover returns who removed label last.
func LastLabelRemover(events []Event, label string) string {
	remover := ""
	for _, event := range events {
		if event.Label == label && event.Kind == "unlabeled" {
			remover = event.Actor
		}
	}
	return remover
}

// Event is one GitHub issue event used for label authors.
type Event struct {
	Kind  string
	Actor string
	Label string
	At    time.Time
	// From and To are the titles of a "renamed" event.
	From, To string
}

// ReopenedAt returns when the issue was reopened last, or the zero time.
func ReopenedAt(events []Event) time.Time {
	var at time.Time
	for _, event := range events {
		if event.Kind == "reopened" && event.At.After(at) {
			at = event.At
		}
	}
	return at
}

// After keeps the events that happened after at.
func After(events []Event, at time.Time) []Event {
	if at.IsZero() {
		return events
	}
	var out []Event
	for _, event := range events {
		if event.At.After(at) {
			out = append(out, event)
		}
	}
	return out
}

// TitleEdits returns the titles that an issue had after each rename, the first
// one included.
func TitleEdits(events []Event) []Edit {
	var out []Edit
	for _, event := range events {
		if event.Kind != "renamed" {
			continue
		}
		if len(out) == 0 {
			out = append(out, Edit{Text: event.From})
		}
		out = append(out, Edit{Editor: event.Actor, At: event.At, Text: event.To})
	}
	return out
}

// NewestFirst sorts the versions of a text.
func NewestFirst(edits []Edit) []Edit {
	out := slices.Clone(edits)
	slices.SortStableFunc(out, func(a, b Edit) int { return b.At.Compare(a.At) })
	return out
}

// Edit is one version of a title or a text.
type Edit struct {
	Editor string
	At     time.Time
	Text   string
	// Lost means that GitHub does not show the text of this version any more.
	Lost bool
}
