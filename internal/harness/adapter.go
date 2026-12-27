package harness

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// Launch is what an adapter needs to start or continue one session.
type Launch struct {
	Settings config.Harness
	Worktree string
	Prompt   string
	// PromptFile holds the same prompt, for a harness that reads it from a file.
	PromptFile string
	// Session is the name of the session. It is empty when the harness chooses
	// the name itself.
	Session string
	// Continue goes on with Session instead of starting it.
	Continue bool
	// ReadOnly lets the session only read, through the MCP servers in Servers.
	ReadOnly bool
	Servers  []string
	// Fedor is the running program, for a harness that needs a watcher.
	Fedor string
}

// Event is what one line of a session log says.
type Event struct {
	// Session is the name that the harness gave to the session.
	Session string
	// Text is something the agent or a person said.
	Text string
	// Error is why the session, or a part of it, failed.
	Error string
	// Until is when a used-up limit ends, in seconds.
	Until int64
	// Input and Output are the model tokens that the harness counted.
	Input, Output int
	// Done means the harness finished without a problem of its own.
	Done bool
}

// Abilities differ between harnesses. The dispatcher asks about them and never
// about the kind of the harness.
type Abilities struct {
	// NamesSession means the dispatcher chooses the name of a session.
	NamesSession bool
	// ParentInstructions means the harness reads AGENTS.md from the directories
	// above the worktree, also above the root of the git repository.
	ParentInstructions bool
	// ServerList are the arguments that list the MCP servers, one line for each
	// with its name first. It costs no model call.
	ServerList []string
	// ServerLogin are the arguments, before the name of a server, that log in to
	// an MCP server for the current directory only. It is empty when a login
	// holds everywhere.
	ServerLogin []string
	// Place is where the application of the harness puts its program, inside the
	// home directory. It counts when the program is not on PATH.
	Place string
}

// readerFile is what an adapter also has when its harness takes the limits of a
// reading session from a file in the directory of the session.
type readerFile interface {
	ReaderFile(servers []string) (name string, text []byte)
}

// Adapter is one harness. Everything that differs between harnesses is here.
type Adapter interface {
	// Program is the command that an instance without its own setting runs.
	Program() string
	// Command returns the program and its arguments for one run.
	Command(launch Launch) (string, []string)
	// Login returns the arguments of a check that succeeds only when somebody
	// is logged in. It costs no model call.
	Login() []string
	// Read understands one line of the log.
	Read(line map[string]any) Event
	Abilities() Abilities
}

var adapters = map[string]Adapter{
	"cursor-cli":  cursor{},
	"claude-code": claude{},
	"codex":       codex{},
	"bb":          bb{},
}

// Kinds are the supported harnesses, in the order in which they are offered.
func Kinds() []string { return slices.Clone(config.HarnessKinds) }

// For returns the adapter of the settings. The settings were checked when they
// were read, so an unknown kind is the default one.
func For(settings config.Harness) Adapter {
	if adapter, ok := adapters[settings.Kind]; ok {
		return adapter
	}
	return cursor{}
}

// program is the command that the operator named, or the usual one.
func program(adapter Adapter, settings config.Harness) string {
	if settings.Command != "" {
		return settings.Command
	}
	return adapter.Program()
}

// locate is program, or the place where the application of the harness put it.
func locate(runner proc.Runner, adapter Adapter, settings config.Harness) string {
	name, place := program(adapter, settings), adapter.Abilities().Place
	if place == "" || settings.Command != "" || proc.Available(runner, name) {
		return name
	}
	home, _ := os.UserHomeDir()
	if path := filepath.Join(home, place); isFile(path) {
		return path
	}
	return name
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func modelArgs(model string) []string {
	if model == "" {
		return nil
	}
	return []string{"--model", model}
}

func full(settings config.Harness) bool { return settings.Permissions == config.PermissionsFull }

// field follows keys into nested objects and returns the text at the end.
func field(line map[string]any, keys ...string) string {
	for _, key := range keys[:len(keys)-1] {
		line, _ = line[key].(map[string]any)
	}
	text, _ := line[keys[len(keys)-1]].(string)
	return text
}

// said joins the text parts of a message.
func said(line map[string]any) string {
	message, _ := line["message"].(map[string]any)
	parts, _ := message["content"].([]any)
	text := ""
	for _, part := range parts {
		if item, ok := part.(map[string]any); ok && item["type"] == "text" {
			text += field(item, "text")
		}
	}
	return text
}

// tokens reads the usage at the end of a run. Tokens from a cache count as
// input. Codex has them in its input already and names them differently.
func tokens(line map[string]any) (int, int) {
	usage, _ := line["usage"].(map[string]any)
	sum := func(names ...string) int {
		total := 0.0
		for _, name := range names {
			number, _ := usage[name].(float64)
			total += number
		}
		return int(total)
	}
	return sum("input_tokens", "cache_read_input_tokens", "cache_creation_input_tokens", "inputTokens", "cacheReadTokens", "cacheWriteTokens"),
		sum("output_tokens", "outputTokens")
}

// streamEvent reads the stream-json format that Cursor CLI and Claude Code
// share.
func streamEvent(line map[string]any) Event {
	event := Event{Session: field(line, "session_id")}
	switch line["type"] {
	case "assistant", "user":
		event.Text = said(line)
	case "result":
		event.Input, event.Output = tokens(line)
		if line["is_error"] != true {
			event.Done = true
			break
		}
		event.Error = field(line, "result")
		if problems, _ := line["errors"].([]any); event.Error == "" && len(problems) > 0 {
			event.Error, _ = problems[0].(string)
		}
	}
	return event
}
