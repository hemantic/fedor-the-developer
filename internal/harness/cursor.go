package harness

// cursor runs Cursor CLI. A resumed session that it does not know becomes a new
// one without a word, so every prompt also names the file with the full task.
type cursor struct{}

func (cursor) Program() string { return "agent" }

func (cursor) Login() []string { return []string{"status"} }

func (cursor) Abilities() Abilities {
	return Abilities{ParentInstructions: true, ServerList: []string{"mcp", "list"}}
}

// Command trusts the worktree the dispatcher made. Commands need --force,
// because a session without a terminal cannot ask. The narrow mode keeps them
// in the sandbox.
func (c cursor) Command(launch Launch) (string, []string) {
	sandbox := "enabled"
	if full(launch.Settings) {
		sandbox = "disabled"
	}
	args := append([]string{}, launch.Settings.ExtraArgs...)
	if launch.ReadOnly {
		args = append(args, "--trust", "--mode", "ask", "--sandbox", "enabled", "--output-format", "stream-json")
	} else {
		args = append(args, "--trust", "--force", "--sandbox", sandbox, "--output-format", "stream-json")
	}
	args = append(args, modelArgs(launch.Settings.Model)...)
	if launch.Continue {
		args = append(args, "--resume", launch.Session)
	}
	return program(c, launch.Settings), append(args, "-p", launch.Prompt)
}

func (cursor) Read(line map[string]any) Event { return streamEvent(line) }
