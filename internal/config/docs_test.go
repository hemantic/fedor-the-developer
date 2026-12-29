package config

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/defaults"
)

var update = flag.Bool("update", false, "write the tables of settings into the document")

const settingsDoc = "../../docs/configuration.md"

// defaultText is the default of a setting as the document shows it.
func defaultText(t *testing.T, file, key string) string {
	t.Helper()
	data, err := defaults.FS.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	for part := range strings.SplitSeq(key, ".") {
		group, _ := value.(map[string]any)
		value = group[part]
	}
	if value == nil || value == "" || reflect.DeepEqual(value, []any{}) {
		return "empty"
	}
	text, _ := json.Marshal(value)
	return "`" + strings.ReplaceAll(strings.Trim(string(text), `"`), `","`, `", "`) + "`"
}

// table is the generated part of the document for one owner.
func table(t *testing.T, owner Owner, file string) string {
	t.Helper()
	var out strings.Builder
	out.WriteString("| Setting | Default | Meaning |\n| --- | --- | --- |\n")
	for _, setting := range Catalog() {
		kind, _, _ := strings.Cut(strings.TrimPrefix(setting.Key, "retries."), ".")
		if setting.Owner != owner || slices.Contains(retryKinds, kind) {
			continue
		}
		fmt.Fprintf(&out, "| `%s` | %s | %s |\n", setting.Key, defaultText(t, file, setting.Key), setting.About)
	}
	if owner == OwnerService {
		fmt.Fprintf(&out, "| `retries.<kind>` | as `retries.default` | The same three values for one kind: `%s` |\n", strings.Join(retryKinds, "`, `"))
	}
	return out.String()
}

var gaps = regexp.MustCompile(`[ ]+|-{3,}`)

func sameTable(a, b string) bool {
	plain := func(text string) string { return gaps.ReplaceAllString(strings.TrimSpace(text), "") }
	return plain(a) == plain(b)
}

// TestSettingsTables compares the document with the catalog and the defaults.
// After a change of either: go test ./internal/config -run Tables -update
func TestSettingsTables(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(settingsDoc)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, item := range []struct {
		owner Owner
		file  string
	}{
		{OwnerProcess, "process.json"},
		{OwnerProject, "project.json"},
		{OwnerRepoIngress, "ingress.json"},
		{OwnerService, "service.json"},
		{OwnerHarness, "harness.json"},
		{OwnerInstanceIngress, "instance-ingress.json"},
	} {
		start, end := "<!-- settings: "+item.file+" -->\n", "<!-- end of settings -->"
		before, rest, found := strings.Cut(text, start)
		shown, after, closed := strings.Cut(rest, end)
		if !found || !closed {
			t.Fatalf("no table for %s", item.file)
		}
		want := table(t, item.owner, item.file)
		switch {
		case sameTable(shown, want):
		case *update:
			text = before + start + "\n" + want + "\n" + end + after
		default:
			t.Errorf("the table of %s is old; run go test ./internal/config -run Tables -update, then make fmt", item.file)
		}
	}
	if *update {
		if err := os.WriteFile(settingsDoc, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if own := table(t, OwnerHarness, "harness.json"); sameTable(own, strings.Replace(own, "narrow", "full", 1)) {
		t.Fatal("a wrong table passes")
	}
}

// leaves lists the settings of a type as the files write them.
func leaves(of reflect.Type, prefix string) map[string]string {
	out := map[string]string{}
	for field := range of.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		inner := field.Type
		switch {
		case field.Anonymous:
			for key, member := range leaves(inner, prefix) {
				out[key] = member
			}
		case inner.Kind() == reflect.Struct:
			for key, member := range leaves(inner, prefix+name+".") {
				out[key] = member
			}
		default:
			out[prefix+name] = field.Name
		}
	}
	return out
}

func TestEverySettingIsDescribedAndUsed(t *testing.T) {
	t.Parallel()
	own, err := os.ReadFile("types.go")
	if err != nil {
		t.Fatal(err)
	}
	source := sources(t, "../config/") + string(own)
	for owner, of := range map[Owner]reflect.Type{
		OwnerProcess: reflect.TypeFor[Process](), OwnerProject: reflect.TypeFor[Project](), OwnerRepoIngress: reflect.TypeFor[RepoIngress](),
		OwnerService: reflect.TypeFor[Service](), OwnerHarness: reflect.TypeFor[Harness](), OwnerInstanceIngress: reflect.TypeFor[InstanceIngress](), OwnerSecrets: reflect.TypeFor[struct {
			Cursor string `json:"CURSOR_API_KEY"`
		}](),
	} {
		fields, known := leaves(of, ""), keysOf(owner)
		for key, field := range fields {
			if !slices.Contains(known, key) {
				t.Errorf("%s %s is not in the catalog", owner, key)
			}
			if owner != OwnerSecrets && !regexp.MustCompile(`\.`+field+`\b`).MatchString(source) {
				t.Errorf("%s %s has no reader", owner, key)
			}
		}
		for _, key := range known {
			if fields[key] == "" {
				t.Errorf("%s %s is in the catalog and not in the files", owner, key)
			}
		}
	}
	for _, setting := range Catalog() {
		if setting.About == "" || setting.File == "" {
			t.Errorf("%s has no description", setting.Key)
		}
	}
}

// environment are the only variables that the program reads. They say where the
// machine keeps things and which shell the person has, and are not settings.
var environment = regexp.MustCompile(`(?:Getenv|LookupEnv)\("?([^")]*)"?\)`)

func foreign(source string) []string {
	var out []string
	for _, found := range environment.FindAllStringSubmatch(source, -1) {
		if found[1] != "PATH" && found[1] != "HOME" && found[1] != "SHELL" {
			out = append(out, found[1])
		}
	}
	return out
}

func TestNoSettingComesFromTheEnvironment(t *testing.T) {
	t.Parallel()
	if found := foreign(sources(t, "none")); len(found) > 0 {
		t.Fatalf("read from the environment: %v", found)
	}
	if len(foreign(`os.Getenv("FEDOR_MAX_SLOTS") + os.LookupEnv(name)`)) != 2 {
		t.Fatal("a variable was not noticed")
	}
}

// TestDocumentedSettingsAreValid reads the examples of settings on the user
// pages as the dispatcher would.
func TestDocumentedSettingsAreValid(t *testing.T) {
	t.Parallel()
	pages, err := filepath.Glob("../../docs/user/*.md")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, page := range pages {
		data, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		for _, block := range regexp.MustCompile("(?s)```json\n(.*?)```").FindAllStringSubmatch(string(data), -1) {
			count++
			if _, err := ParseProcess(block[1]); err == nil {
				continue
			}
			var scope RepoIngress
			if err := decodeOwned("ingress.json", false, []byte(block[1]), &scope); err != nil {
				_, process := ParseProcess(block[1])
				t.Errorf("%s: %v; %v\n%s", page, process, err, block[1])
			}
		}
	}
	if count == 0 {
		t.Fatal("no example was found")
	}
}
