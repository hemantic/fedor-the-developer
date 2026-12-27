package release

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// answers replies to the calls that contain a key. "!" refuses the call.
type answers map[string]string

func (a answers) LookPath(name string) (string, error) { return name, nil }

func (a answers) Run(_ context.Context, _, name string, args ...string) (proc.Result, error) {
	call := name + " " + strings.Join(args, " ")
	for key, text := range a {
		if strings.Contains(call, key) {
			if text == "!" {
				return proc.Result{}, errors.New("refused: " + call)
			}
			return proc.Result{Stdout: text}, nil
		}
	}
	return proc.Result{}, errors.New("unexpected: " + call)
}

func world(change answers) answers {
	out := answers{
		"releases": `[{"tag_name":"v1.4.9"},{"tag_name":"v1.4.10"},{"tag_name":"nightly"},{"tag_name":"v1.3.0"}]`,
		"run list": `[{"headSha":"abc"}]`, "merge-base --is-ancestor v1.4.10 abc": "", "diff --name-only v1.4.10 abc -- internal defaults": "internal/x\n",
	}
	for key, text := range change {
		out[key] = text
	}
	return out
}

func TestNext(t *testing.T) {
	t.Parallel()
	for name, item := range map[string]struct {
		change answers
		raise  string
		want   Plan
	}{
		"the last part grows": {nil, "patch", Plan{Version: "1.4.11", Commit: "abc", Previous: "1.4.10"}},
		"the button, minor":   {nil, "minor", Plan{Version: "1.5.0", Commit: "abc", Previous: "1.4.10"}},
		"the button, major":   {nil, "major", Plan{Version: "2.0.0", Commit: "abc", Previous: "1.4.10"}},
		"the first release":   {answers{"releases": "[]"}, "patch", Plan{Version: "0.1.0", Commit: "abc"}},
		"no green commit":     {answers{"run list": "[]"}, "patch", Plan{Previous: "1.4.10", Reason: "no commit of main has passed its checks"}},
		"nothing changed":     {answers{"diff --name-only v1.4.10 abc -- internal defaults": "\n"}, "major", Plan{Commit: "abc", Previous: "1.4.10", Reason: "nothing that a release contains has changed since v1.4.10"}},
		"an old green commit": {answers{"merge-base --is-ancestor v1.4.10 abc": "!"}, "patch", Plan{Commit: "abc", Previous: "1.4.10", Reason: "the newest commit that passed its checks is older than v1.4.10"}},
	} {
		got, err := Next(context.Background(), world(item.change), Input{Repository: "o/r", Workflow: "CI", Branch: "main", Raise: item.raise, Paths: []string{"internal", "defaults"}})
		if err != nil || got != item.want {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
	}
}

func TestRun(t *testing.T) {
	t.Parallel()
	good := []string{"--repo", "o/r", "--workflow", "CI", "internal", "defaults"}
	for name, item := range map[string]struct {
		args   []string
		change answers
		code   int
		want   string
	}{
		"a release":     {good, nil, 0, "version=1.4.11\ncommit=abc\nprevious=1.4.10\n"},
		"no release":    {good, answers{"run list": "[]"}, 0, "No release: no commit of main"},
		"no releases":   {good, answers{"releases": "!"}, 1, "refused"},
		"no JSON":       {good, answers{"releases": "<html>"}, 1, "the answer of gh api"},
		"no runs":       {good, answers{"run list": "!"}, 1, "refused"},
		"no diff":       {good, answers{"diff --name-only v1.4.10 abc -- internal defaults": "!"}, 1, "refused"},
		"no paths":      {good[:4], nil, 2, "release needs"},
		"a wrong part":  {append([]string{"--raise", "more"}, good...), nil, 2, "release needs"},
		"a wrong flag":  {[]string{"--other"}, nil, 2, "other"},
		"no repository": {[]string{"x"}, nil, 2, "release needs"},
	} {
		var out bytes.Buffer
		if code := Run(item.args, world(item.change), &out, &out); code != item.code || !strings.Contains(out.String(), item.want) {
			t.Fatalf("%s: %d %s", name, code, out.String())
		}
	}
}
