package retry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

// File is the durable retry state of one instance.
type File struct {
	Tasks map[string]Task `json:"tasks"`
}

// Load reads retries.json. A missing file is empty state.
func Load(path string) (File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return File{Tasks: map[string]Task{}}, nil
		}
		return File{}, ferr.Wrap(ferr.KindIO, "read retries", err)
	}
	var file File
	if err := json.Unmarshal(data, &file); err != nil {
		return File{}, ferr.Wrap(ferr.KindConfig, "retries.json", err)
	}
	if file.Tasks == nil {
		file.Tasks = map[string]Task{}
	}
	return file, nil
}

// Save writes retries.json atomically.
func Save(path string, file File) error {
	if file.Tasks == nil {
		file.Tasks = map[string]Task{}
	}
	return durable.WriteJSON(path, file)
}

// ResetIssue resets the counts of one issue and records the reason. When the
// same failure returns, its count goes on from the earlier value, so an agent
// cannot reset itself forever. Only /retry from a person starts from zero.
func ResetIssue(path, historyDir string, issue int, reason string, now time.Time) (Task, error) {
	file, err := Load(path)
	if err != nil {
		return Task{}, err
	}
	key := strconv.Itoa(issue)
	task := AgentRetry(file.Tasks[key])
	task.Reason = reason
	file.Tasks[key] = task
	if err := Save(path, file); err != nil {
		return Task{}, err
	}
	if err := appendHistory(historyDir, issue, reason, now); err != nil {
		return Task{}, err
	}
	return task, nil
}

func appendHistory(historyDir string, issue int, reason string, now time.Time) error {
	if err := os.MkdirAll(historyDir, 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "history directory", err)
	}
	line := now.UTC().Format(time.RFC3339) + " retry " + strconv.Itoa(issue) + " " + reason + "\n"
	path := filepath.Join(historyDir, "retries.log")
	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return ferr.Wrap(ferr.KindIO, "retry history", err)
	}
	if err := os.WriteFile(path, append(existing, line...), 0o644); err != nil {
		return ferr.Wrap(ferr.KindIO, "retry history", err)
	}
	return nil
}
