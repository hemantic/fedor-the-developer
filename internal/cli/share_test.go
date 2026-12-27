package cli

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

// share puts records on GitHub. Each pair is a ref under refs/fedor/ and its
// text.
func (w *world) share(records ...string) {
	refs, texts := "", ""
	for i := 0; i < len(records); i += 2 {
		sha := strings.ReplaceAll(records[i], "/", "-")
		refs += sha + "\trefs/fedor/" + records[i] + "\n"
		texts += sha + " " + records[i+1] + "\x00"
	}
	w.answers["ls-remote"], w.answers["log --no-walk"] = refs, texts
}

func active(labels string) string {
	return `{"labels":[` + labels + `],"active":"` + time.Now().UTC().Format(time.RFC3339) + `"}`
}

func TestInitAddsAnotherInstance(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	has(t, w.fedor(ExitOK, "init"), "already has the instance "+dir.Name, "--take-labels")
	has(t, w.answer("no\n", ExitOK, "init"), "Add another one?", "does not change it")
	has(t, w.answer("q\n", ExitOK, "init"), "Cancelled")
	has(t, w.answer("yes\nq\n", ExitOK, "init", "--config", "minimal"), dir.Name+": takes no labels", "it never started", "Cancelled")
	has(t, w.answer("yes\nui\nq\n", ExitOK, "init", "--config", "minimal"), "Which roles move to it?", "Cancelled")
	has(t, w.answer("yes\nui\nlanding\nno\n", ExitOK, "init", "--config", "minimal", "--harness", "cursor-cli"), "with the labels ui", "take over the roles landing", "Cancelled")
	w.fedor(ExitOK, "init", "--config", "minimal", "--take-labels", "ui")
	list, err := instance.List(w.home)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %v", list, err)
	}
	has(t, w.fedor(ExitOK, "status"), "takes the labels ui")
	has(t, w.fedor(ExitUsage, "pause"), "--instance")
}

func TestStatusShowsOtherInstances(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	w.share("instances/"+dir.Name, active(""), "instances/far", `{"labels":["docs"],"active":"2026-01-01T00:00:00Z"}`,
		"roles/general", `{"holder":"`+dir.Name+`"}`, "roles/landing", `{"holder":"far"}`, "claims/12", `{"owner":"far"}`, "claims/13", `{"owner":"far","ended":true}`)
	has(t, w.fedor(ExitOK, "status"), "has the roles general", "other instance far: takes docs; roles landing; silent since 2026-01-01 00:00 UTC; works on #12", "no instance has the roles ingress")
	has(t, w.fedor(ExitOK, "why", "12"), "#12 belongs to the instance far")
	has(t, w.fedor(ExitFail, "why", "13"), "has no task for issue 13")
	w.fail["ls-remote"] = true
	has(t, w.fedor(ExitOK, "status"), "the other instances could not be read")
	has(t, w.fedor(ExitFail, "why", "12"), "has no task for issue 12")
}

func TestTuneMovesRoles(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	has(t, w.answer("no\n", ExitOK, "tune", "--roles", "landing"), "The roles landing move to "+dir.Name, "Cancelled")
	has(t, w.answer("yes\n", ExitOK, "tune", "--roles", "landing"), "are written")
	has(t, w.fedor(ExitUsage, "tune", "--roles", "king"), "there is no role king")
	has(t, w.fedor(ExitOK, "tune", "--take-labels", "ui"), "are written")
	has(t, w.fedor(ExitUsage, "tune", "--undo", "--roles", "landing"), "--undo")
	has(t, w.fedor(ExitOK, "tune", "--undo"), "Took back takeLabels")
}

func TestRemovePassesTheRolesOn(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	mine := []string{"instances/" + dir.Name, active(""), "roles/landing", `{"holder":"` + dir.Name + `"}`}
	w.share(append(mine, "claims/12", `{"owner":"`+dir.Name+`"}`)...)
	has(t, w.fedor(ExitFail, "remove", "--yes"), "still owns #12")
	w.share(append(mine, "instances/far", active(""))...)
	has(t, w.fedor(ExitOK, "remove", "--dry-run"), "The roles landing go to far")
	has(t, w.fedor(ExitUsage, "remove", "--yes", "--roles-to", "near"), "no other instance near")
	w.fail["push"] = true
	w.fedor(ExitFail, "remove", "--yes")
	w.fail["push"] = false
	w.share(mine...)
	w.fail["ls-remote"] = true
	w.fedor(ExitFail, "remove", "--yes")
	must(t, os.RemoveAll(w.checkout))
	has(t, w.fedor(ExitOK, "remove", "--yes", "--instance", dir.Name), "stay as they are", "Removed")
}

func TestRemoveSeesATicketTakenMeanwhile(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	w.after = func(call string) {
		if strings.Contains(call, "bootout") {
			w.share("claims/12", `{"owner":"`+dir.Name+`"}`)
		}
	}
	has(t, w.fedor(ExitFail, "remove", "--yes"), "still owns #12")
	if _, err := os.Stat(dir.InstanceJSON()); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.LoadSlots(dir.Slots()); err != nil {
		t.Fatal(err)
	}
}
