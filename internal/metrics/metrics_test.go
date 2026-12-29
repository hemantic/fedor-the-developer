package metrics

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	t.Parallel()
	gauges, counters := Values{}, Values{}
	gauges.Flag("dispatch_up", true)
	gauges.Flag("dispatch_rate_limited", false)
	gauges.Add("dispatch_slots", 2, "plan", "sdk")
	counters.Add("dispatch_tokens_total", 1.5, "12", "implement", "a \"b\"\\c\n", "input")
	counters.Add("dispatch_tokens_total", 1, "12", "implement", "a \"b\"\\c\n", "input")
	text := Render("example-app-abc123", gauges, counters)
	for _, want := range []string{
		"# TYPE dispatch_up gauge\ndispatch_up{instance=\"example-app-abc123\"} 1\n",
		"dispatch_rate_limited{instance=\"example-app-abc123\"} 0\n",
		`dispatch_slots{instance="example-app-abc123",phase="plan",owner="sdk"} 2`,
		`dispatch_tokens_total{instance="example-app-abc123",issue="12",stage="implement",model="a \"b\"\\c\n",kind="input"} 2.5`,
		"# TYPE dispatch_publish_total counter\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("no %s in\n%s", want, text)
		}
	}
}

func TestCountersSurvive(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "metrics.json")
	values := Load(path)
	values.Add("dispatch_ticks_total", 3, "ok")
	if err := values.Save(path); err != nil {
		t.Fatal(err)
	}
	if got := Load(path); got["dispatch_ticks_total"]["ok"] != 3 {
		t.Fatal(got)
	}
	for _, text := range []string{"{", "null"} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		Load(path).Add("dispatch_ticks_total", 1, "ok")
	}
}

// The user page names the same metrics, types, and labels as the file.
func TestUserPageHasTheCatalog(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile(filepath.Join("..", "..", "docs", "user", "metrics.md"))
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string][]string{}
	for _, row := range regexp.MustCompile("(?m)^\\| `(dispatch_[a-z_]+)`\\s*\\| (\\w+)\\s*\\| ([^|]*)\\|").FindAllStringSubmatch(string(page), -1) {
		var labels []string
		for _, label := range regexp.MustCompile("`([a-z]+)`").FindAllStringSubmatch(row[3], -1) {
			labels = append(labels, label[1])
		}
		rows[row[1]] = append([]string{row[2]}, labels...)
	}
	for _, metric := range Catalog {
		want := append([]string{metric.Type, "instance"}, metric.Labels...)
		if strings.Join(rows[metric.Name], " ") != strings.Join(want, " ") {
			t.Errorf("%s: the page says %v, the program %v", metric.Name, rows[metric.Name], want)
		}
	}
	if len(rows) != len(Catalog) {
		t.Errorf("the page has %d metrics, the program %d", len(rows), len(Catalog))
	}
}

func TestParse(t *testing.T) {
	t.Parallel()
	got := Parse(`# HELP dispatch_tokens_total Tokens.
dispatch_tokens_total{instance="a",kind="in",model="x\"\\y"} 1200
dispatch_claimable{instance="a"} 0
dispatch_claimable{instance="a"} many
dispatch_other 1
dispatch_up{instance="a"} 1
`)
	want := []Sample{
		{Name: "dispatch_tokens_total", Labels: map[string]string{"kind": "in", "model": `x"\y`}, Value: 1200},
		{Name: "dispatch_up", Labels: map[string]string{}, Value: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}
