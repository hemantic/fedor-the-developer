// Package metrics writes the Prometheus text file of one instance. The catalog
// here and docs/user/metrics.md name the same metrics.
package metrics

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/durable"
)

// The two types of metrics.
const (
	Gauge   = "gauge"
	Counter = "counter"
)

// Metric is one entry of the catalog.
type Metric struct {
	Name string
	Type string
	Help string
	// Labels come after instance, in this order.
	Labels []string
}

// Catalog lists every metric in the order of the file.
var Catalog = []Metric{
	{"dispatch_up", Gauge, "1 when the instance service process is alive", nil},
	{"dispatch_metrics_generated_unixtime", Gauge, "Unix time when this file was last rewritten", nil},
	{"dispatch_last_tick_unixtime", Gauge, "Unix time of the last completed tick", nil},
	{"dispatch_tick_age_seconds", Gauge, "Seconds since the last completed tick", nil},
	{"dispatch_tick_duration_seconds", Gauge, "Duration of the last tick", nil},
	{"dispatch_ticks_total", Counter, "Ticks by result", []string{"result"}},
	{"dispatch_tick_errors_total", Counter, "Tick failures by step", []string{"step"}},
	{"dispatch_healthy", Gauge, "0 when the last health verdict is degraded, otherwise 1", nil},
	{"dispatch_health_checks_total", Counter, "Health checks by verdict", []string{"verdict"}},
	{"dispatch_rate_limited", Gauge, "1 while the GitHub budget of the account is used up", nil},
	{"dispatch_sdk_paused", Gauge, "1 while new harness sessions are paused after failures", nil},
	{"dispatch_main_guard", Gauge, "1 while the merge queue waits for the checks of the base branch", nil},
	{"dispatch_graphql_nodes", Gauge, "Estimated GitHub GraphQL cost of the last tick", nil},
	{"dispatch_slots", Gauge, "Slots by phase and owner", []string{"phase", "owner"}},
	{"dispatch_tasks", Gauge, "Tasks by work bucket", []string{"status"}},
	{"dispatch_in_flight", Gauge, "Slots that occupy a place of this instance", nil},
	{"dispatch_in_flight_max", Gauge, "Place limit of this instance", nil},
	{"dispatch_claimable", Gauge, "Tickets that are ready to take and not yet claimed", nil},
	{"dispatch_stall_slots", Gauge, "Slots that occupy a place without progress for the stall interval", nil},
	{"dispatch_gate_slots", Gauge, "Slots by last observed CI gate", []string{"gate"}},
	{"dispatch_false_needs_input", Gauge, "Slots that wait for a person although their checks passed", nil},
	{"dispatch_run_stale", Gauge, "Harness sessions that wrote nothing for the stall interval", nil},
	{"dispatch_outcome_invalid", Gauge, "Slot result files that cannot be read", nil},
	{"dispatch_git_bare", Gauge, "1 when the checkout or the merge queue worktree is a bare repository", nil},
	{"dispatch_awaiting_ci_seconds", Gauge, "Seconds that the slot of an issue has waited for CI", []string{"issue", "gate", "class"}},
	{"dispatch_ci_class_total", Counter, "CI failures by class", []string{"class"}},
	{"dispatch_ci_watchdog_total", Counter, "Times CI was started again because it stayed silent", nil},
	{"dispatch_mq_items", Gauge, "Merge queue items by status", []string{"status"}},
	{"dispatch_mq_depth", Gauge, "Items still waiting in the merge queue", nil},
	{"dispatch_mq_oldest_age_seconds", Gauge, "Age of the oldest unfinished merge queue item", nil},
	{"dispatch_launches_total", Counter, "Harness sessions started by kind", []string{"prompt"}},
	{"dispatch_rework_total", Counter, "Sessions that return a task to work", []string{"issue", "prompt"}},
	{"dispatch_run_active_seconds_total", Counter, "Seconds of finished harness sessions", []string{"stage", "model"}},
	{"dispatch_tokens_total", Counter, "Model tokens reported by the harness", []string{"issue", "stage", "model", "kind"}},
	{"dispatch_tokens_available", Gauge, "1 when any token count has been recorded", nil},
	{"dispatch_publish_total", Counter, "Publish attempts by result", []string{"result"}},
	{"dispatch_heal_launches_total", Counter, "Self-heal attempts by kind and result", []string{"kind", "result"}},
}

// Values are numbers by metric name and by the values of its labels.
type Values map[string]map[string]float64

// separator cannot be in a label value that this program writes.
const separator = "\x1f"

// Add grows one series.
func (v Values) Add(name string, by float64, labels ...string) {
	series := v[name]
	if series == nil {
		series = map[string]float64{}
		v[name] = series
	}
	series[strings.Join(labels, separator)] += by
}

// Flag adds 1 or 0.
func (v Values) Flag(name string, on bool) {
	value := 0.0
	if on {
		value = 1
	}
	v.Add(name, value)
}

// Load reads saved counters. A missing or damaged file starts them again, as
// Prometheus expects of a counter that was lost.
func Load(path string) Values {
	values := Values{}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &values) != nil || values == nil {
		return Values{}
	}
	return values
}

// Save writes the counters.
func (v Values) Save(path string) error { return durable.WriteJSON(path, v) }

var escape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

// Render writes the text file of one instance.
func Render(instance string, gauges, counters Values) string {
	var out strings.Builder
	for _, metric := range Catalog {
		values := gauges
		if metric.Type == Counter {
			values = counters
		}
		fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s %s\n", metric.Name, metric.Help, metric.Name, metric.Type)
		series := values[metric.Name]
		for _, key := range slices.SortedFunc(maps.Keys(series), cmp.Compare[string]) {
			labels := `instance="` + escape.Replace(instance) + `"`
			if len(metric.Labels) > 0 {
				for i, value := range strings.SplitN(key, separator, len(metric.Labels)) {
					labels += "," + metric.Labels[i] + `="` + escape.Replace(value) + `"`
				}
			}
			fmt.Fprintf(&out, "%s{%s} %s\n", metric.Name, labels, strconv.FormatFloat(series[key], 'f', -1, 64))
		}
	}
	return out.String()
}

// Sample is one number of a written file. Labels leave the instance out.
type Sample struct {
	Name   string            `json:"name"`
	Labels map[string]string `json:"labels"`
	Value  float64           `json:"value"`
}

var (
	sampleLine = regexp.MustCompile(`^(\w+)\{(.*)\} (\S+)$`)
	labelPair  = regexp.MustCompile(`(\w+)="((?:[^"\\]|\\.)*)"`)
	unescape   = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\n`, "\n")
)

// Parse reads the numbers other than zero from the file of one instance.
func Parse(text string) []Sample {
	out := []Sample{}
	for line := range strings.Lines(text) {
		found := sampleLine.FindStringSubmatch(strings.TrimSpace(line))
		if found == nil {
			continue
		}
		value, err := strconv.ParseFloat(found[3], 64)
		if err != nil || value == 0 {
			continue
		}
		sample := Sample{Name: found[1], Labels: map[string]string{}, Value: value}
		for _, pair := range labelPair.FindAllStringSubmatch(found[2], -1) {
			if pair[1] != "instance" {
				sample.Labels[pair[1]] = unescape.Replace(pair[2])
			}
		}
		out = append(out, sample)
	}
	return out
}
