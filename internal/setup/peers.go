package setup

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

// None as a list of labels or roles means an empty list.
const None = "none"

// words reads a list that a person wrote with commas.
func words(text string) []string {
	list := []string{}
	for word := range strings.SplitSeq(text, ",") {
		if word = strings.TrimSpace(word); word != "" && word != None && !slices.Contains(list, word) {
			list = append(list, word)
		}
	}
	return list
}

func readRoles(text string) ([]string, error) {
	roles := words(text)
	for _, role := range roles {
		if !slices.Contains(claims.Roles, role) {
			return nil, &Stop{Reason: ReasonUsage, Flag: "--roles", Message: "there is no role " + role + "; the roles are " + strings.Join(claims.Roles, ", ")}
		}
	}
	return roles, nil
}

// findPeers reads which instances serve the repository, on any machine. A dry
// run reads them through an empty repository of its own.
func (m Machine) findPeers(ctx context.Context, offer *Offer) error {
	checkout := offer.Checkout
	if m.DryRun {
		dir, err := os.MkdirTemp("", "fedor-dry-run-")
		if err != nil {
			return ferr.Wrap(ferr.KindIO, "dry run", err)
		}
		defer func() { _ = os.RemoveAll(dir) }()
		// Its settings say how to reach GitHub.
		file, err := m.Runner.Run(ctx, checkout, "git", "rev-parse", "--path-format=absolute", "--git-path", "config")
		err = errors.Join(err, m.git(ctx, dir, "init", "--quiet"), m.git(ctx, dir, "config", "include.path", strings.TrimSpace(file.Stdout)))
		if err != nil {
			return err
		}
		checkout = dir
	}
	store := claims.Store{Runner: m.Runner, Checkout: checkout}
	view, err := store.Read(ctx)
	if err != nil {
		return err
	}
	offer.Instances = view.Members(time.Now())
	known := func(member claims.Member) bool { return member.Name == offer.Existing }
	if offer.Existing != "" && !slices.ContainsFunc(offer.Instances, known) {
		offer.Instances = append(offer.Instances, claims.Member{Name: offer.Existing, Labels: []string{}, Roles: []string{}, Tasks: []int{}, Silent: true})
	}
	return nil
}

// unfinished stops a second setup while the first one still waits. Both would
// propose the same files.
func (m Machine) unfinished(name string) error {
	if name == "" {
		return nil
	}
	state, err := registry.LoadSetup((instance.Dir{Home: m.Home, Name: name}).Setup())
	if err == nil && state.Config != "" && !state.Done {
		return &Stop{Reason: ReasonFailed, Message: "the setup of " + name + " is not finished", Next: "fedor status --instance " + name}
	}
	return err
}

// decideShare checks what a new instance takes from the ones that already
// serve the repository.
func (m Machine) decideShare(offer Offer, choice Choice, plan *Plan) error {
	if len(offer.Instances) > 0 && choice.TakeLabels == "" && choice.Roles == "" {
		var names []string
		for _, member := range offer.Instances {
			names = append(names, member.Name)
		}
		return &Stop{Reason: ReasonUsage, Flag: "--take-labels", Message: "the repository already has " + strings.Join(names, ", ") + "; say which ticket labels the new instance takes, or " + None}
	}
	var err error
	plan.TakeLabels = words(choice.TakeLabels)
	plan.Roles, err = readRoles(choice.Roles)
	for _, label := range plan.TakeLabels {
		switch {
		case slices.Contains(offer.present, label):
		case choice.Config == ConfigMinimal:
			plan.Warnings = append(plan.Warnings, "GitHub has no label "+label)
		default:
			plan.Labels = append(plan.Labels, label)
		}
	}
	return err
}

// TakeRoles gives roles of the repository to an instance. The ones it already
// has stay as they are.
func (m Machine) TakeRoles(ctx context.Context, dir instance.Dir, rec instance.Record, roles []string) ([]string, error) {
	if len(roles) == 0 {
		return nil, nil
	}
	layers, err := config.Load(config.Source{Instance: dir, Base: func(string) (string, bool, error) { return "", false, nil }})
	if err != nil {
		return nil, err
	}
	store := claims.Store{Runner: m.Runner, Checkout: rec.Checkout, Name: rec.Name}
	view, err := store.Read(ctx)
	if err != nil {
		return nil, err
	}
	var changed []string
	roles = slices.DeleteFunc(slices.Clone(roles), func(role string) bool { return view.Roles[role] == rec.Name })
	for _, role := range roles {
		changed = append(changed, "role "+role)
	}
	if len(roles) == 0 {
		return nil, nil
	}
	item, ok := view.Instances[rec.Name]
	if !ok {
		item.Active = time.Now().UTC().Truncate(time.Second)
	}
	item.Labels = layers.Service.TakeLabels
	if err := store.Announce(ctx, view, rec.Name, item, roles); err != nil {
		return nil, err
	}
	return changed, nil
}

// Leaving is what GitHub knows about an instance that goes away.
type Leaving struct {
	Roles []string `json:"roles"`
	// Next gets the roles. It is empty when no other instance is left.
	Next string `json:"next,omitempty"`

	store claims.Store
	view  *claims.View
}

// Leave checks that an instance can go away: it owns no task, and somebody
// gets its roles.
func (m Machine) Leave(ctx context.Context, rec instance.Record, next string) (Leaving, error) {
	out := Leaving{Roles: []string{}, store: claims.Store{Runner: m.Runner, Checkout: rec.Checkout, Name: rec.Name}}
	var err error
	if out.view, err = out.store.Read(ctx); err != nil {
		return out, err
	}
	if owned := out.view.Owned(rec.Name); len(owned) > 0 {
		return out, &Stop{Reason: ReasonFailed, Message: rec.Name + " still owns " + claims.Numbers(owned) + "; finish them, close them, or comment /transfer <instance> on them", Next: "fedor status --instance " + rec.Name}
	}
	var others, awake []string
	for _, member := range out.view.Members(time.Now()) {
		if member.Name == rec.Name {
			out.Roles = member.Roles
			continue
		}
		others = append(others, member.Name)
		if !member.Silent {
			awake = append(awake, member.Name)
		}
	}
	switch {
	case next != "" && !slices.Contains(others, next):
		return out, &Stop{Reason: ReasonUsage, Flag: "--roles-to", Message: "the repository has no other instance " + next}
	case next != "" || len(out.Roles) == 0 || len(others) == 0:
		out.Next = next
	case len(awake) == 1:
		out.Next = awake[0]
	default:
		return out, &Stop{Reason: ReasonUsage, Flag: "--roles-to", Message: "choose who gets the roles " + strings.Join(out.Roles, ", ") + ": " + strings.Join(others, ", ")}
	}
	return out, nil
}

// Forget removes the record of the instance and passes its roles on.
func (l Leaving) Forget(ctx context.Context) error {
	return l.store.Forget(ctx, l.view, l.store.Name, l.Next)
}
