package harness

import (
	"encoding/json"
	"path/filepath"
)

// cursor runs Cursor CLI. A resumed session that it does not know becomes a new
// one without a word, so every prompt also names the file with the full task.
type cursor struct{}

func (cursor) Program() string { return "agent" }

func (cursor) Login() []string { return []string{"status"} }

func (cursor) Abilities() Abilities {
	return Abilities{ParentInstructions: true, ServerList: []string{"mcp", "list"}, ServerLogin: []string{"mcp", "login"}}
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
		// Its mode for questions refuses every MCP server, so ReaderFile holds
		// the limits. Without --force a session refuses what no rule allows.
		args = append(args, "--trust", "--sandbox", "enabled", "--output-format", "stream-json")
	} else {
		args = append(args, "--trust", "--force", "--sandbox", sandbox, "--output-format", "stream-json")
	}
	args = append(args, modelArgs(launch.Settings.Model)...)
	if launch.Continue {
		args = append(args, "--resume", launch.Session)
	}
	return program(c, launch.Settings), append(args, "-p", launch.Prompt)
}

// readingTools are the names of tools that only read.
var readingTools = []string{"find_*", "get_*", "list_*", "query_*", "read_*", "search_*"}

// ReaderFile allows the reading tools of the named servers and nothing else.
func (cursor) ReaderFile(servers []string) (string, []byte) {
	allow := []string{}
	for _, server := range servers {
		for _, tool := range readingTools {
			allow = append(allow, "Mcp("+server+":"+tool+")")
		}
	}
	text, _ := json.Marshal(map[string]any{"permissions": map[string]any{"allow": allow, "deny": []string{"Shell(*)", "Write(**)", "WebFetch(*)"}}})
	return filepath.Join(".cursor", "cli.json"), text
}

func (cursor) Read(line map[string]any) Event { return streamEvent(line) }
