package landing

import (
	"slices"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/rules"
)

func TestRunsOnQueue(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"on: [push, pull_request]\njobs:\n":                                             true,
		"on:\n  push:\n":                                                                true,
		"on:\n  push:\n  pull_request:\n":                                               true,
		"on:\n  push:\n    branches: [main]\n  pull_request:\n":                         false,
		"on:\n  push:\n    branches:\n      - main\n\n      - merge-queue\njobs:\n":     true,
		"on:\n  push:\n    branches:\n      - main\n  pull_request:\n    branches: '*'": false,
		"on:\n  push:\n    branches: ['**']\n":                                          true,
		"on:\n  pull_request:\n":                                                        false,
	} {
		if runsOnQueue(text) != want {
			t.Fatalf("%q: want %v", text, want)
		}
	}
}

func TestObstacles(t *testing.T) {
	t.Parallel()
	known := func(name string, value any) rules.Rule {
		return rules.Rule{Name: name, State: rules.StateKnown, Value: value}
	}
	free := rules.Rule{Name: "nativeMergeQueue", State: rules.StateAbsent}
	const anyPush = "on: push\n"
	for name, item := range map[string]struct {
		method, workflow string
		list             []rules.Rule
		want             []string
	}{
		"clear":       {"queue", anyPush, []rules.Rule{free}, nil},
		"unread file": {"queue", "", []rules.Rule{free}, nil},
		"native":      {"queue", anyPush, []rules.Rule{known("nativeMergeQueue", true)}, []string{"native-queue"}},
		"unknown":     {"queue", anyPush, nil, []string{"native-queue"}},
		"no push":     {"queue", anyPush, []rules.Rule{free, known("pushRestricted", true)}, []string{"push"}},
		"by request":  {"pull-request", "on: pull_request\n", []rules.Rule{free, known("pushRestricted", true), known("mergeMethods", []string{"squash"})}, nil},
		"no method":   {"pull-request", anyPush, []rules.Rule{free, known("linearHistory", true), known("mergeMethods", []string{"merge"})}, []string{"merge-method"}},
		"approvals":   {"queue", anyPush, []rules.Rule{free, known("requiredApprovals", 2)}, []string{"approvals"}},
		"workflow":    {"queue", "on: pull_request\njobs:\n  a:\n    if: github.event.pull_request.draft == false\n", []rules.Rule{free}, []string{"drafts", "queue-ci"}},
	} {
		process := config.Process{BaseBranch: "main", CI: config.CI{Enabled: true, Workflow: "Tests", Job: "test"}, Landing: config.Landing{Method: item.method}}
		var got []string
		for _, found := range Obstacles(process, rules.Report{Rules: item.list}, item.workflow) {
			got = append(got, found.Name)
		}
		if !slices.Equal(got, item.want) {
			t.Fatalf("%s: %v, want %v", name, got, item.want)
		}
	}
	if Obstacles(config.Process{}, rules.Report{}, "") != nil {
		t.Fatal("without CI nothing lands anyway")
	}
}
