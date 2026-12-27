package harness

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
)

// Problem is a failure of the harness itself. It is not a fault of the task.
type Problem string

const (
	// ProblemNone means the harness worked.
	ProblemNone Problem = ""
	// ProblemLogin means nobody is logged in, or the login expired.
	ProblemLogin Problem = "login"
	// ProblemLimit means the usage limit of the account is reached.
	ProblemLimit Problem = "limit"
)

// Report is what the log says about the last run of a session.
type Report struct {
	Session string
	Problem Problem
	// Detail is the harness's own words about a failure of any kind.
	Detail string
	// Until is when a used-up limit ends. It is zero when nobody said.
	Until time.Time
	// Input and Output are the model tokens of the run.
	Input, Output int
}

// runMark starts each run in the log of a session.
const runMark = `{"type":"fedor.run"}`

var (
	loginText = regexp.MustCompile(`(?i)not logged in|not authenticated|authentication|unauthori[sz]ed|\b401\b|/login|(agent|codex) login|invalid api key|token (has )?expired`)
	limitText = regexp.MustCompile(`(?i)usage limit|hit your .*limit|limit (is )?reached|rate.?limit|too many requests|\b429\b|quota|out of credits`)
)

// ReadReport reads the last run in a session log.
func ReadReport(settings config.Harness, path string) Report {
	text, _ := os.ReadFile(path)
	run := string(text)
	if i := strings.LastIndex(run, runMark); i >= 0 {
		run = run[i+len(runMark):]
	}
	report, last, done := Report{}, "", false
	eachEvent(For(settings), run, func(raw string, event Event) {
		report.Input += event.Input
		report.Output += event.Output
		if event.Session != "" {
			report.Session = event.Session
		}
		if event.Until != 0 {
			report.Until = time.Unix(event.Until, 0)
		}
		switch {
		case event.Done:
			done = true
		case event.Error != "":
			report.Detail, done = event.Error, false
		case raw != "":
			last = raw
		}
	})
	if done {
		return Report{Session: report.Session, Input: report.Input, Output: report.Output}
	}
	if report.Detail == "" {
		// A program that never came to a session says why in plain text.
		report.Detail = last
	}
	switch {
	case limitText.MatchString(report.Detail):
		report.Problem = ProblemLimit
	case loginText.MatchString(report.Detail):
		report.Problem = ProblemLogin
	}
	return report
}

// Messages returns what was said in a session, for people and for other
// sessions of the same task.
func Messages(settings config.Harness, path string) (string, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var parts []string
	eachEvent(For(settings), string(text), func(_ string, event Event) {
		if said := strings.TrimSpace(event.Text); said != "" {
			parts = append(parts, said)
		}
	})
	return strings.Join(parts, "\n\n"), nil
}

// Answer returns the last message of a session.
func Answer(settings config.Harness, path string) string {
	text, _ := os.ReadFile(path)
	last := ""
	eachEvent(For(settings), string(text), func(_ string, event Event) {
		if said := strings.TrimSpace(event.Text); said != "" {
			last = said
		}
	})
	return last
}

// eachEvent calls use for each line. raw is the text of a line that is not an
// event.
func eachEvent(adapter Adapter, text string, use func(raw string, event Event)) {
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		var data map[string]any
		if json.Unmarshal([]byte(line), &data) != nil {
			use(line, Event{})
			continue
		}
		use("", adapter.Read(data))
	}
}
