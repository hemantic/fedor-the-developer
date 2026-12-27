package harness

import "strings"

// codex runs Codex CLI.
type codex struct{}

func (codex) Program() string { return "codex" }

func (codex) Login() []string { return []string{"login", "status"} }

func (codex) Abilities() Abilities { return Abilities{} }

func (c codex) Command(launch Launch) (string, []string) {
	args := append([]string{}, launch.Settings.ExtraArgs...)
	args = append(args, "exec", "--json", "--skip-git-repo-check")
	if launch.ReadOnly {
		args = append(args, "--sandbox", "read-only")
	} else if full(launch.Settings) {
		args = append(args, "--dangerously-bypass-approvals-and-sandbox")
	} else {
		args = append(args, "--sandbox", "workspace-write", "-c", "sandbox_workspace_write.network_access=true")
	}
	args = append(args, modelArgs(launch.Settings.Model)...)
	if launch.Continue {
		args = append(args, "resume", launch.Session)
	}
	return program(c, launch.Settings), append(args, launch.Prompt)
}

func (codex) Read(line map[string]any) Event {
	switch line["type"] {
	case "thread.started":
		return Event{Session: field(line, "thread_id")}
	case "turn.completed":
		input, output := tokens(line)
		return Event{Done: true, Input: input, Output: output}
	case "turn.failed":
		return Event{Error: field(line, "error", "message")}
	case "error":
		// A lost connection is reported and tried again.
		if message := field(line, "message"); !strings.HasPrefix(message, "Reconnecting") {
			return Event{Error: message}
		}
	case "item.completed":
		if field(line, "item", "type") == "agent_message" {
			return Event{Text: field(line, "item", "text")}
		}
	}
	return Event{}
}
