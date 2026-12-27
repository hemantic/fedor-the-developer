// Package claims keeps the records that the instances of one repository share.
// Each record is a commit without files under refs/fedor/, so it starts no CI,
// stands in no list of branches, and changes only by a conditional push.
package claims

import (
	"slices"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/retry"
)

// Beat is how often a running instance renews its record, and Silence is how
// long a record may stay old before the instance counts as silent.
const (
	Beat    = time.Hour
	Silence = 24 * time.Hour
)

// The roles that one instance of a repository holds.
const (
	RoleGeneral = "general"
	RoleLanding = "landing"
	RoleIngress = "ingress"
)

// Roles lists every role.
var Roles = []string{RoleGeneral, RoleLanding, RoleIngress}

// The kinds of writes to a shared task.
const (
	OpLabels  = "labels"
	OpPublish = "publish"
	OpLand    = "land"
	OpCleanup = "cleanup"
)

// Op is one write to the shared task that was allowed to start. Unknown means
// that its sender got no clear answer. ID of a landing is the pushed commit.
type Op struct {
	By      string `json:"by"`
	Kind    string `json:"kind"`
	ID      string `json:"id,omitempty"`
	Unknown bool   `json:"unknown,omitempty"`
}

// Handover is a request to give the task to another instance. Force means that
// a person repeated it although a write has no clear answer.
type Handover struct {
	To    string `json:"to"`
	Force bool   `json:"force,omitempty"`
}

// The reasons why the landing instance gives a task back to its owner.
const (
	// ReturnAgain has the owner check everything once more.
	ReturnAgain = "again"
	// ReturnWaits names a condition that ends by itself.
	ReturnWaits = "waits"
	// ReturnStopped needs a person.
	ReturnStopped = "stopped"
	// ReturnConflict means the change conflicts with the base branch.
	ReturnConflict = "conflict"
	// ReturnFailed carries the evidence of a failed batch.
	ReturnFailed = "failed"
	// ReturnMoved means GitHub did not merge a head that was fine before.
	ReturnMoved = "moved"
	// ReturnLanded names the commit that is in the base branch now.
	ReturnLanded = "landed"
)

// Return is the answer of the landing instance.
type Return struct {
	Kind   string `json:"kind"`
	Title  string `json:"title,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Task is the last safe state on GitHub from which any instance can go on.
type Task struct {
	Slug   string     `json:"slug"`
	Branch string     `json:"branch"`
	Head   string     `json:"head,omitempty"`
	PR     int        `json:"pr,omitempty"`
	Draft  bool       `json:"draft,omitempty"`
	Phase  string     `json:"phase"`
	Wait   retry.Wait `json:"wait"`
	Policy string     `json:"policy"`
	// Revision is a commit of the base branch that holds the policy.
	Revision string `json:"revision,omitempty"`
	// Saved is a branch with work that the pull request does not have.
	Saved string `json:"saved,omitempty"`
	// Unsent is a branch with what the last owner had not published.
	Unsent   string `json:"unsent,omitempty"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Plan     string `json:"plan,omitempty"`
	Approved bool   `json:"approved,omitempty"`
	// Seen lists the comments that the agent has already got.
	Seen     []int  `json:"seen,omitempty"`
	Land     bool   `json:"land,omitempty"`
	Reviewed string `json:"reviewed,omitempty"`
	// Taken and Update mean a pull request that somebody else opened.
	Taken  bool `json:"taken,omitempty"`
	Update bool `json:"update,omitempty"`
	// Chat means a person works on the task in a chat.
	Chat bool `json:"chat,omitempty"`
}

// Claim says who owns one ticket. An ended claim stays, so that the next one
// takes the next attempt.
type Claim struct {
	Owner      string    `json:"owner"`
	Attempt    int       `json:"attempt"`
	Generation int       `json:"generation"`
	Ended      bool      `json:"ended,omitempty"`
	Task       Task      `json:"task"`
	Ops        []Op      `json:"ops,omitempty"`
	Handover   *Handover `json:"handover,omitempty"`
	// Command is the last comment with a transfer command that was handled.
	Command int `json:"command,omitempty"`
	// Ready is the exact commit that may land, since ReadyAt.
	Ready   string    `json:"ready,omitempty"`
	ReadyAt time.Time `json:"readyAt,omitzero"`
	Return  *Return   `json:"return,omitempty"`
	// Notice names the silence that was reported last. Marked means that the
	// ticket still shows it.
	Notice string `json:"notice,omitempty"`
	Marked bool   `json:"marked,omitempty"`
	// Problem is why the last handover or start could not go on.
	Problem string `json:"problem,omitempty"`
}

// Settled reports that no write to the task can still take effect.
func (c Claim) Settled() bool { return len(c.Ops) == 0 }

// Has reports whether an instance registered a write of this kind.
func (c Claim) Has(by, kind string) bool {
	return slices.ContainsFunc(c.Ops, func(op Op) bool { return op.By == by && op.Kind == kind })
}

// Begin registers a write. A second one of the same kind takes the place of the
// first: every kind of write is repeated until GitHub shows its result.
func (c *Claim) Begin(op Op) {
	c.Settle(op.By, op.Kind)
	c.Ops = append(c.Ops, op)
}

// Settle removes the writes of one kind that an instance registered.
func (c *Claim) Settle(by, kind string) {
	c.Ops = slices.DeleteFunc(slices.Clone(c.Ops), func(op Op) bool { return op.By == by && op.Kind == kind })
}

// Instance is what a dispatcher tells the others about itself.
type Instance struct {
	Labels []string  `json:"labels"`
	Active time.Time `json:"active"`
}

// Role names the instance that holds a role.
type Role struct {
	Holder string `json:"holder"`
}

// View is every shared record at one moment.
type View struct {
	Claims    map[int]Claim
	Instances map[string]Instance
	Roles     map[string]string
	// Newer means that a later version wrote a record in a format that this one
	// does not know. Nothing is changed then.
	Newer bool
	refs  map[string]string
}

// Silent reports that an instance did not renew its record for a day. One
// without a record is silent too.
func (v *View) Silent(name string, now time.Time) bool {
	item, ok := v.Instances[name]
	return !ok || now.Sub(item.Active) >= Silence
}

// Silence identifies one period of silence.
func (v *View) Silence(name string) string {
	return name + " " + v.Instances[name].Active.UTC().Format(time.RFC3339)
}

// Fits reports whether an instance may take a ticket with these labels. A
// specialist takes the tickets with its labels. The general instance takes the
// rest, and what belongs to a silent specialist. An instance whose own record
// is silent or missing takes nothing until it writes the record: the others
// have reported this silence already, so nobody would hear of a new task.
func (v *View) Fits(name string, labels []string, now time.Time) bool {
	if v.Silent(name, now) {
		return false
	}
	takes := func(item Instance) bool {
		return slices.ContainsFunc(item.Labels, func(label string) bool { return slices.Contains(labels, label) })
	}
	if takes(v.Instances[name]) {
		return true
	}
	if v.Roles[RoleGeneral] != name {
		return false
	}
	for other, item := range v.Instances {
		if other != name && takes(item) && !v.Silent(other, now) {
			return false
		}
	}
	return true
}

// Watches reports whether an instance looks after the tasks of silent ones: the
// general one does, and any other when the general one is silent.
func (v *View) Watches(name string, now time.Time) bool {
	general := v.Roles[RoleGeneral]
	return general == name || v.Silent(general, now)
}
