package harness

import (
	"strings"
	"unicode"
)

// claude runs Claude Code.
type claude struct{}

func (claude) Program() string { return "claude" }

func (claude) Login() []string { return []string{"auth", "status"} }

func (claude) Abilities() Abilities {
	return Abilities{NamesSession: true, ServerList: []string{"mcp", "list"}}
}

func (c claude) Command(launch Launch) (string, []string) {
	args := append([]string{}, launch.Settings.ExtraArgs...)
	if launch.ReadOnly {
		// It gets no tool of its own, only the ones of the named servers.
		args = append(args, "--tools", "ToolSearch", "--permission-mode", "dontAsk", "--allowedTools", allowed(launch.Servers))
	} else if full(launch.Settings) {
		args = append(args, "--dangerously-skip-permissions")
	} else {
		args = append(args, "--permission-mode", "acceptEdits", "--allowedTools", "Bash,Edit,Write,WebFetch,WebSearch")
	}
	args = append(args, "--output-format", "stream-json", "--verbose")
	args = append(args, modelArgs(launch.Settings.Model)...)
	if launch.Continue {
		args = append(args, "--resume", launch.Session)
	} else {
		args = append(args, "--session-id", launch.Session)
	}
	return program(c, launch.Settings), append(args, "-p", launch.Prompt)
}

func allowed(servers []string) string {
	names := make([]string, len(servers))
	for i, server := range servers {
		names[i] = "mcp__" + strings.Map(func(char rune) rune {
			if char == '-' || char == '_' || char < unicode.MaxASCII && (unicode.IsLetter(char) || unicode.IsDigit(char)) {
				return char
			}
			return '_'
		}, server)
	}
	return strings.Join(names, ",")
}

func (claude) Read(line map[string]any) Event {
	if line["type"] != "rate_limit_event" {
		return streamEvent(line)
	}
	info, _ := line["rate_limit_info"].(map[string]any)
	if info["status"] != "rejected" {
		return Event{}
	}
	until, _ := info["resetsAt"].(float64)
	return Event{Error: "the usage limit is reached", Until: int64(until)}
}
