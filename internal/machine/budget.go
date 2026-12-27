package machine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// The two kinds of GitHub requests. Each has a budget of its own.
const (
	REST    = "rest"
	GraphQL = "graphql"
)

// Budget is what GitHub said about one kind of requests.
type Budget struct {
	Limit     int       `json:"limit"`
	Remaining int       `json:"remaining"`
	Reset     time.Time `json:"reset"`
	// Until stops every instance of the account after a refusal.
	Until time.Time `json:"until"`
}

// Used reports whether no request may be sent now.
func (b Budget) Used(now time.Time) bool {
	return now.Before(b.Until) || b.Limit > 0 && b.Remaining == 0 && now.Before(b.Reset)
}

// Account is ~/.fedor/machine/github/<account>.json.
type Account struct {
	Name string            `json:"name"`
	Read time.Time         `json:"read"`
	APIs map[string]Budget `json:"apis"`
}

// Used names the kind of requests that is used up, and when it comes back.
func (a Account) Used(now time.Time) (string, time.Time) {
	for _, api := range []string{REST, GraphQL} {
		if budget := a.APIs[api]; budget.Used(now) {
			if now.Before(budget.Until) {
				return api, budget.Until
			}
			return api, budget.Reset
		}
	}
	return "", time.Time{}
}

// Low reports whether a budget is below the reserve. After its reset time the
// old number says nothing.
func (a Account) Low(now time.Time, percent int) bool {
	for _, budget := range a.APIs {
		if budget.Limit > 0 && now.Before(budget.Reset) && budget.Remaining*100 < budget.Limit*percent {
			return true
		}
	}
	return false
}

// refusalPause is how long to wait when GitHub refused without a time. Its
// documents ask for at least a minute.
const refusalPause = time.Minute

var (
	refusedText = regexp.MustCompile(`(?i)rate limit|abuse detection`)
	accountName = regexp.MustCompile(`^[A-Za-z0-9_.\[\]-]+$`)
)

// GitHub runs programs and watches the calls of gh. Every instance of one
// account shares what is learned here.
type GitHub struct {
	proc.Runner
	Home home.Paths
	Now  func() time.Time

	mu      sync.Mutex
	gh      string
	account string
	spent   int
}

// Use names the gh program of the instance.
func (g *GitHub) Use(program string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.gh = program
}

func (g *GitHub) program() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.gh
}

// Run sends a call of gh only while its budget lasts.
func (g *GitHub) Run(ctx context.Context, dir, name string, args ...string) (proc.Result, error) {
	if name != g.program() {
		return g.Runner.Run(ctx, dir, name, args...)
	}
	api := apiOf(args)
	if budget := g.Account().APIs[api]; budget.Used(g.Now()) {
		return proc.Result{ExitCode: 1}, ferr.New(ferr.KindProcess, "the GitHub budget for "+api+" requests is used up")
	}
	if api == GraphQL {
		g.mu.Lock()
		g.spent++
		g.mu.Unlock()
	}
	result, err := g.Runner.Run(ctx, dir, name, args...)
	if err != nil && refusedText.MatchString(err.Error()+result.Stderr) {
		g.refused(ctx, api)
	}
	return result, err
}

// Spent returns the number of GraphQL requests since the last call. Each one
// costs at least one point.
func (g *GitHub) Spent() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	spent := g.spent
	g.spent = 0
	return spent
}

// apiOf tells the kind of a call. gh reads and changes issues and pull requests
// through GraphQL.
func apiOf(args []string) string {
	if len(args) > 1 && (args[0] == "issue" || args[0] == "pr" || args[0] == "api" && args[1] == "graphql") {
		return GraphQL
	}
	return REST
}

// Refresh asks GitHub for both budgets. This request costs nothing.
func (g *GitHub) Refresh(ctx context.Context) Account {
	account := g.Account()
	if _, until := account.Used(g.Now()); g.Now().Before(until) {
		return account
	}
	g.mu.Lock()
	name := g.account
	g.mu.Unlock()
	if name == "" {
		result, err := g.Runner.Run(ctx, "", g.program(), "api", "user", "--jq", ".login")
		name = strings.TrimSpace(result.Stdout)
		if err != nil || !accountName.MatchString(name) {
			return account
		}
		g.mu.Lock()
		g.account = name
		g.mu.Unlock()
	}
	budgets, ok := g.read(ctx)
	if !ok {
		return g.Account()
	}
	g.store(func(apis map[string]Budget) {
		for api, budget := range budgets {
			budget.Until = apis[api].Until
			apis[api] = budget
		}
	})
	return g.Account()
}

func (g *GitHub) read(ctx context.Context) (map[string]Budget, bool) {
	result, err := g.Runner.Run(ctx, "", g.program(), "api", "rate_limit")
	if err != nil {
		return nil, false
	}
	type number struct {
		Limit     int   `json:"limit"`
		Remaining int   `json:"remaining"`
		Reset     int64 `json:"reset"`
	}
	var raw struct {
		Resources struct {
			Core    number `json:"core"`
			GraphQL number `json:"graphql"`
		} `json:"resources"`
	}
	if json.Unmarshal([]byte(result.Stdout), &raw) != nil {
		return nil, false
	}
	out := map[string]Budget{}
	for api, item := range map[string]number{REST: raw.Resources.Core, GraphQL: raw.Resources.GraphQL} {
		if item.Limit > 0 {
			out[api] = Budget{Limit: item.Limit, Remaining: item.Remaining, Reset: time.Unix(item.Reset, 0)}
		}
	}
	return out, true
}

// refused records what GitHub said after it turned a call down.
func (g *GitHub) refused(ctx context.Context, api string) {
	budgets, _ := g.read(ctx)
	g.store(func(apis map[string]Budget) {
		budget := apis[api]
		if fresh, ok := budgets[api]; ok {
			budget = fresh
		}
		// Too many calls at once are refused although the hour is not used up.
		budget.Until = g.Now().Add(refusalPause)
		if budget.Remaining == 0 && budget.Reset.After(budget.Until) {
			budget.Until = budget.Reset
		}
		apis[api] = budget
	})
}

func (g *GitHub) path() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.account == "" {
		return ""
	}
	return accountPath(g.Home, g.account)
}

func accountPath(paths home.Paths, name string) string {
	return filepath.Join(paths.Machine(), "github", name+".json")
}

// Account returns the shared budget of this account. A damaged file knows
// nothing until the next answer of GitHub.
func (g *GitHub) Account() Account {
	path := g.path()
	if path == "" {
		return Account{}
	}
	return readAccount(path)
}

func readAccount(path string) Account {
	var account Account
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &account) != nil {
		return Account{}
	}
	return account
}

func (g *GitHub) store(edit func(apis map[string]Budget)) {
	path := g.path()
	if path == "" {
		return
	}
	hold, err := lock.Shared(strings.TrimSuffix(path, ".json") + ".lock")
	if err != nil {
		return
	}
	defer func() { _ = hold.Close() }()
	account := readAccount(path)
	if account.APIs == nil {
		account.APIs = map[string]Budget{}
	}
	account.Name, account.Read = strings.TrimSuffix(filepath.Base(path), ".json"), g.Now()
	edit(account.APIs)
	_ = durable.WriteJSON(path, account)
}

// Accounts returns the budgets of every account that the instances use.
func Accounts(paths home.Paths) []Account {
	files, _ := filepath.Glob(accountPath(paths, "*"))
	slices.Sort(files)
	var out []Account
	for _, path := range files {
		if account := readAccount(path); account.Name != "" {
			out = append(out, account)
		}
	}
	return out
}
