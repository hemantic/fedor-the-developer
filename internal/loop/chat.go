package loop

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

// stopSession ends a session and everything it started.
var stopSession = func(session *harness.Session) error { return session.Stop(context.Background()) }

// Handoff gives the slot of cwd to a chat.
func Handoff(dir StatePaths, cwd string) error {
	hold, err := lock.Shared(dir.StateLock())
	if err != nil {
		return err
	}
	defer func() { _ = hold.Close() }()
	slots, err := registry.LoadSlots(dir.Slots())
	if err != nil {
		return err
	}
	key, item, ok := slotByWorktree(slots, cwd)
	if !ok {
		return ferr.New(ferr.KindNotFound, "no slot matches this worktree")
	}
	if item.Job != registry.JobNone {
		return ferr.New(ferr.KindConflict, "the dispatcher is publishing or preparing this worktree; try again in a minute")
	}
	session := harness.Attach(item.SessionPID, item.SessionStart, item.Worktree)
	if err := stopSession(session); err != nil {
		return err
	}
	item.SessionPID = 0
	item.Owner = slot.OwnerChat
	item.Side = ""
	item.Wait = retry.WaitChat
	slots.Slots[key] = item
	writeOwner(item)
	_ = writeSlotFile(item.Worktree, "briefing.md", briefingText(item))
	return registry.SaveSlots(dir.Slots(), slots)
}

func briefingText(item registry.Slot) string {
	var b strings.Builder
	b.WriteString("# Slot briefing\n\n")
	b.WriteString(item.Stored.Title)
	b.WriteString("\n\n")
	b.WriteString(item.Stored.Body)
	if item.Inbox != "" {
		b.WriteString("\n\n")
		b.WriteString(item.Inbox)
	}
	b.WriteString("\n")
	return b.String()
}

// Release gives a chat-held slot back to the harness.
func Release(dir StatePaths, cwd string) error {
	hold, err := lock.Shared(dir.StateLock())
	if err != nil {
		return err
	}
	defer func() { _ = hold.Close() }()
	slots, err := registry.LoadSlots(dir.Slots())
	if err != nil {
		return err
	}
	key, item, ok := slotByWorktree(slots, cwd)
	if !ok {
		return ferr.New(ferr.KindNotFound, "no slot matches this worktree")
	}
	if !slot.ChatKeepsTask(item.Owner) {
		return ferr.New(ferr.KindConflict, "no chat holds this slot")
	}
	item.Owner = slot.Release(item.Owner)
	item.Wait = retry.WaitRunning
	item = addInbox(item, "The operator returned this task from a chat. Read the changes in the worktree and continue from them.")
	if retries, err := retry.Load(dir.Retries()); err == nil && retries.Tasks[key].Wait == retry.WaitPerson {
		item.Wait = retry.WaitPerson
	}
	slots.Slots[key] = item
	writeOwner(item)
	return registry.SaveSlots(dir.Slots(), slots)
}

// StatePaths are the files that a chat command changes.
type StatePaths interface {
	Slots() string
	Retries() string
	StateLock() string
}

func slotByWorktree(slots registry.File, cwd string) (string, registry.Slot, bool) {
	cwd = resolvePath(cwd)
	for key, item := range slots.Slots {
		root := resolvePath(item.Worktree)
		if cwd == root || strings.HasPrefix(cwd, root+string(filepath.Separator)) {
			return key, item, true
		}
	}
	return "", registry.Slot{}, false
}

func resolvePath(path string) string {
	path = filepath.Clean(path)
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return resolved
}
