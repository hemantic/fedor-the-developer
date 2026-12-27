package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/loop"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

// runLand records or takes back the request to merge one task. The service
// merges it when its checks and the rules of the repository allow it.
func runLand(c *call) outcome {
	number, bad := c.issue()
	if bad != nil {
		return outcome{Err: bad}
	}
	item, stopped, ok := c.one()
	if !ok {
		return stopped
	}
	slots, err := registry.LoadSlots(item.dir.Slots())
	if err != nil {
		return failed(err)
	}
	key, ok := loop.FindTask(slots, number)
	if !ok {
		return outcome{Err: &problem{
			Code:    ExitFail,
			Message: fmt.Sprintf("%d is not a task of %s or its pull request; a pull request without a task, also one from a fork, is merged on GitHub", number, item.rec.Name),
		}, Next: "fedor status"}
	}
	task := slots.Slots[key]
	client, process, err := c.landTarget(item)
	if err != nil {
		return failed(err)
	}
	cancel := c.has(flagCancel)
	if !cancel && !process.CI.Enabled {
		return outcome{Err: &problem{Code: ExitFail, Message: loop.CIOffAnswer}}
	}
	can, err := client.CanWrite(context.Background())
	if err != nil {
		return failed(err)
	}
	if !can {
		return outcome{Err: &problem{Code: ExitFail, Message: "the gh account has no write access to " + item.rec.Repository}}
	}
	if c.dry() {
		if cancel {
			return outcome{Text: fmt.Sprintf("Would take back the request to merge issue %d.\n", task.Issue)}
		}
		return outcome{Text: fmt.Sprintf("Would ask to merge issue %d.\n", task.Issue)}
	}
	if cancel {
		if err := dropLand(client, process.Labels.Land, task); err != nil {
			return failed(err)
		}
	}
	return c.saveLand(item, number, cancel)
}

// dropLand removes the label too: one that stays would ask again.
func dropLand(client github.Client, label string, task registry.Slot) error {
	for _, target := range []int{task.Issue, task.PR} {
		if target == 0 {
			continue
		}
		if err := client.DropLabel(context.Background(), target, label); err != nil {
			return err
		}
	}
	return nil
}

func (c *call) landTarget(item target) (github.Client, config.Process, error) {
	layers, err := config.Load(config.Source{Instance: item.dir})
	if err != nil {
		return github.Client{}, config.Process{}, err
	}
	policy, err := registry.LoadPolicy(item.dir.Policy())
	if err != nil {
		return github.Client{}, config.Process{}, err
	}
	if policy.Active.ID != "" {
		layers.Process = policy.Process
	}
	owner, repo, _ := strings.Cut(item.rec.Repository, "/")
	return github.Client{Runner: c.opt.Runner, GH: layers.Harness.GHCommand, Owner: owner, Repo: repo}, layers.Process, nil
}

func (c *call) saveLand(item target, number int, cancel bool) outcome {
	task, err := loop.SetLand(item.dir, number, !cancel)
	if err != nil {
		return failed(err)
	}
	out := outcome{
		Changed: []string{"land"},
		Result:  map[string]any{"issue": task.Issue, "pullRequest": task.PR, "land": !cancel, "instance": item.rec.Name},
		Text:    fmt.Sprintf("Issue %d merges when its checks and the rules of the repository allow it. See fedor why %d.\n", task.Issue, task.Issue),
	}
	if cancel {
		out.Text = fmt.Sprintf("The request to merge issue %d is taken back.\n", task.Issue)
	}
	if !lock.Live(item.dir.Lock()) {
		out.Warnings = []string{"the service does not run, so nothing merges until it starts"}
	}
	return out
}
