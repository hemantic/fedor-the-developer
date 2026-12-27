package claims

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

const (
	root         = "refs/fedor/"
	claimsRoot   = root + "claims/"
	instanceRoot = root + "instances/"
	rolesRoot    = root + "roles/"
	// tries is how often a change is repeated after another instance was first.
	tries = 4
	// chunk keeps one command line short.
	chunk = 200
	// unreadable owns a record that this version cannot read.
	unreadable = "?"
	// format is the number of the format of the records. It grows when an earlier
	// version would damage what a later one writes.
	format = 1
)

// ErrLost means that another instance changed a record first.
var ErrLost = errors.New("another instance changed the record first")

// ErrNewer means that this version may not change the records any more.
var ErrNewer = errors.New("another dispatcher of this repository writes its records in a newer format; update Fedor on this machine")

// ErrSkip lets a change leave one of several claims as it is.
var ErrSkip = errors.New("the claim stays as it is")

// Store reads and changes the records through git. It costs no request of the
// GitHub API.
type Store struct {
	Runner proc.Runner
	// Checkout is a clone whose origin is the repository.
	Checkout string
	// Name is the instance that writes. It is the author of every record, so
	// two instances never make the same commit.
	Name  string
	texts map[string]string
	// tree is the empty tree of every record.
	tree string
}

func (s *Store) git(ctx context.Context, args ...string) (string, error) {
	result, err := s.Runner.Run(ctx, s.Checkout, "git", args...)
	return strings.TrimSpace(result.Stdout), err
}

// Read returns every record. Nothing is decided when it fails.
func (s *Store) Read(ctx context.Context) (*View, error) {
	refs, err := s.list(ctx, root+"*")
	if err != nil {
		return nil, err
	}
	if err := s.load(ctx, refs); err != nil {
		return nil, err
	}
	view := &View{Claims: map[int]Claim{}, Instances: map[string]Instance{}, Roles: map[string]string{}, refs: refs}
	for ref := range refs {
		s.decode(view, ref)
	}
	return view, nil
}

func (s *Store) list(ctx context.Context, patterns ...string) (map[string]string, error) {
	text, err := s.git(ctx, append([]string{"ls-remote", "origin"}, patterns...)...)
	if err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "read "+root, err)
	}
	refs := map[string]string{}
	for line := range strings.Lines(text) {
		if sha, ref, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
			refs[ref] = sha
		}
	}
	return refs, nil
}

// load reads the texts of the records that this process has not seen yet.
func (s *Store) load(ctx context.Context, refs map[string]string) error {
	if s.texts == nil {
		s.texts = map[string]string{}
	}
	var missing []string
	for _, sha := range refs {
		if _, ok := s.texts[sha]; !ok && !slices.Contains(missing, sha) {
			missing = append(missing, sha)
		}
	}
	for part := range slices.Chunk(missing, chunk) {
		if s.show(ctx, part) == nil {
			continue
		}
		if err := s.fetch(ctx, part...); err != nil {
			return ferr.Wrap(ferr.KindProcess, "read the records", err)
		}
		if err := s.show(ctx, part); err != nil {
			return ferr.Wrap(ferr.KindProcess, "read the records", err)
		}
	}
	return nil
}

func (s *Store) fetch(ctx context.Context, shas ...string) error {
	_, err := s.git(ctx, append([]string{"fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "origin"}, shas...)...)
	return err
}

func (s *Store) show(ctx context.Context, shas []string) error {
	text, err := s.git(ctx, append([]string{"log", "--no-walk=unsorted", "--format=%H %B%x00"}, shas...)...)
	if err != nil {
		return err
	}
	for _, item := range strings.Split(text, "\x00") {
		if sha, body, ok := strings.Cut(strings.TrimSpace(item), " "); ok {
			s.texts[sha] = strings.TrimSpace(body)
		}
	}
	return nil
}

// decode puts one record in its place. What this version cannot read belongs
// to somebody else.
func (s *Store) decode(view *View, ref string) {
	text := []byte(s.texts[view.refs[ref]])
	var head struct {
		Format int `json:"format"`
	}
	if json.Unmarshal(text, &head) == nil && head.Format > format {
		view.Newer = true
	}
	if name, ok := strings.CutPrefix(ref, claimsRoot); ok {
		number, err := strconv.Atoi(name)
		if err != nil {
			return
		}
		var claim Claim
		if json.Unmarshal(text, &claim) != nil || claim.Owner == "" {
			claim = Claim{Owner: unreadable}
		}
		view.Claims[number] = claim
		return
	}
	if name, ok := strings.CutPrefix(ref, instanceRoot); ok {
		var item Instance
		_ = json.Unmarshal(text, &item)
		view.Instances[name] = item
		return
	}
	if name, ok := strings.CutPrefix(ref, rolesRoot); ok {
		var role Role
		_ = json.Unmarshal(text, &role)
		view.Roles[name] = role.Holder
	}
}

// write puts all records in place at once, or none of them. A nil record
// removes its ref. Every ref must still hold what view says.
func (s *Store) write(ctx context.Context, view *View, records map[string]any) error {
	if view.Newer {
		return ErrNewer
	}
	if s.tree == "" {
		tree, err := s.git(ctx, "hash-object", "-t", "tree", "-w", "/dev/null")
		if err != nil {
			return ferr.Wrap(ferr.KindProcess, "write a record", err)
		}
		s.tree = tree
	}
	var err error
	args := []string{"push", "--quiet", "--no-verify", "--atomic"}
	var specs []string
	next := map[string]string{}
	for ref, record := range records {
		old := view.refs[ref]
		if record != nil {
			if next[ref], err = s.commit(ctx, old, record); err != nil {
				return err
			}
		}
		args = append(args, "--force-with-lease="+ref+":"+old)
		specs = append(specs, next[ref]+":"+ref)
	}
	_, pushErr := s.git(ctx, append(append(args, "origin"), specs...)...)
	if pushErr != nil {
		if err := s.explain(ctx, view, next, records, pushErr); err != nil {
			return err
		}
	}
	for ref := range records {
		sha, kept := next[ref]
		if kept {
			view.refs[ref] = sha
			s.decode(view, ref)
			continue
		}
		delete(view.refs, ref)
		delete(view.Instances, strings.TrimPrefix(ref, instanceRoot))
		delete(view.Roles, strings.TrimPrefix(ref, rolesRoot))
	}
	return nil
}

func (s *Store) commit(ctx context.Context, parent string, record any) (string, error) {
	fields, _ := json.Marshal(record)
	text := fmt.Sprintf(`{"format":%d,%s`, format, fields[1:])
	// The text of a ticket may be too long for a command line.
	file, err := os.CreateTemp("", "fedor-record-")
	if err != nil {
		return "", ferr.Wrap(ferr.KindIO, "write a record", err)
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, writeErr := file.WriteString(text)
	writeErr = errors.Join(writeErr, file.Close())
	args := []string{"-c", "user.name=" + s.Name, "-c", "user.email=fedor@localhost", "commit-tree", s.tree, "-F", file.Name()}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	sha, err := s.git(ctx, args...)
	if err != nil && parent != "" && s.fetch(ctx, parent) == nil {
		// Nothing in the clone refers to a record, so git may have dropped the
		// one that this process read weeks ago.
		sha, err = s.git(ctx, args...)
	}
	if err := errors.Join(writeErr, err); err != nil {
		return "", ferr.Wrap(ferr.KindProcess, "write a record", err)
	}
	s.texts[sha] = text
	return sha, nil
}

// explain finds out what became of a failed push. The answer may have been
// lost after the records changed.
func (s *Store) explain(ctx context.Context, view *View, next map[string]string, records map[string]any, pushErr error) error {
	refs, err := s.list(ctx, root+"*")
	if err != nil {
		return ferr.Wrap(ferr.KindProcess, "write a record", pushErr)
	}
	done, same := true, true
	for ref := range records {
		done = done && refs[ref] == next[ref]
		same = same && refs[ref] == view.refs[ref]
	}
	switch {
	case done:
		return nil
	case same:
		return ferr.Wrap(ferr.KindProcess, "GitHub did not take a record under "+root, pushErr)
	default:
		return ErrLost
	}
}

// Update changes the claims of some tickets together. change sees the current
// record of each and refuses all with an error, or leaves one out with
// ErrSkip. When another instance was first, the records are read again.
func (s *Store) Update(ctx context.Context, view *View, issues []int, change func(issue int, claim *Claim) error) error {
	for range tries {
		records := map[string]any{}
		for _, issue := range issues {
			claim := view.Claims[issue]
			err := change(issue, &claim)
			if errors.Is(err, ErrSkip) {
				continue
			}
			if err != nil {
				return err
			}
			records[claimRef(issue)] = claim
		}
		if len(records) == 0 {
			return nil
		}
		err := s.write(ctx, view, records)
		if !errors.Is(err, ErrLost) {
			return err
		}
		fresh, err := s.Read(ctx)
		if err != nil {
			return err
		}
		*view = *fresh
	}
	return ErrLost
}

// Announce writes the record of one instance and gives it roles, together.
func (s *Store) Announce(ctx context.Context, view *View, name string, item Instance, roles []string) error {
	records := map[string]any{instanceRoot + name: item}
	for _, role := range roles {
		records[rolesRoot+role] = Role{Holder: name}
	}
	return s.write(ctx, view, records)
}

// Forget removes the record of an instance and gives its roles to another one.
// Without a next holder, the roles stand free.
func (s *Store) Forget(ctx context.Context, view *View, name, next string) error {
	records := map[string]any{}
	if _, ok := view.Instances[name]; ok {
		records[instanceRoot+name] = nil
	}
	for role, holder := range view.Roles {
		switch {
		case holder != name:
		case next == "":
			records[rolesRoot+role] = nil
		default:
			records[rolesRoot+role] = Role{Holder: next}
		}
	}
	if len(records) == 0 {
		return nil
	}
	return s.write(ctx, view, records)
}

func claimRef(issue int) string { return fmt.Sprintf("%s%d", claimsRoot, issue) }
