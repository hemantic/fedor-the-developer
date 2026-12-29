//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

const versionVar = "github.com/hemantic/fedor-the-developer/internal/cli.Version"

// publish puts a release of this source on GitHub. wrap may replace its
// program; it gets the name of the real one beside it.
func (w *world) publish(version string, age time.Duration, wrap func(real string) string) {
	w.t.Helper()
	dir := w.t.TempDir()
	program := filepath.Join(dir, "fedor")
	build := exec.Command("go", "build", "-ldflags", "-X "+versionVar+"="+version, "-o", program, "../cmd/fedor")
	if out, err := build.CombinedOutput(); err != nil {
		w.t.Fatalf("build %s: %v\n%s", version, err, out)
	}
	if wrap != nil {
		real := filepath.Join(w.tools, "real-"+version)
		if err := os.Rename(program, real); err != nil {
			w.t.Fatal(err)
		}
		w.write(program, wrap(real))
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	archive := filepath.Join(w.tools, "releases", "v"+version, "fedor_"+runtime.GOOS+"_"+arch+".tar.gz")
	if err := os.MkdirAll(filepath.Dir(archive), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if out, err := exec.Command("tar", "-czf", archive, "-C", dir, "fedor").CombinedOutput(); err != nil {
		w.t.Fatalf("pack: %v %s", err, out)
	}
	w.editGH(func(st ghState) {
		if st["latest"] == nil || st["latest"] == "" {
			st["latest"] = "v" + version
		}
		st.add("releases", map[string]any{"tag": "v" + version, "published": time.Now().Add(-age).Format(time.RFC3339)})
	})
}

// install runs the published command: the script arrives on standard input.
func (w *world) install(dir string, args ...string) (string, int) {
	w.t.Helper()
	script, err := os.Open(filepath.Join("..", "install.sh"))
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = script.Close() }()
	cmd := exec.Command("sh", append([]string{"-s", "--"}, args...)...)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, w.env(), script
	var diagnostics strings.Builder
	cmd.Stderr = &diagnostics
	out, err := cmd.Output()
	w.t.Log(diagnostics.String())
	if exit, ok := err.(*exec.ExitError); ok {
		return string(out) + diagnostics.String(), exit.ExitCode()
	}
	if err != nil {
		w.t.Fatal(err)
	}
	return string(out), 0
}

func (w *world) current() string {
	return strings.TrimSpace(w.read(filepath.Join(w.home, ".fedor", "app", "current")))
}

// installed connects the checkout with the version 1.0.0 and speeds it up.
func (w *world) installed() {
	w.t.Helper()
	w.connected()
	out, code := w.install(w.checkout, "--harness", "cursor-cli", "--config", "base", "--no-ci", "--autoupdate", "off", "--json")
	var got reply
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || !got.OK {
		w.t.Fatalf("install %d %v\n%s", code, err, out)
	}
	if w.current() != "1.0.0" {
		w.t.Fatal(w.current())
	}
	w.bin = filepath.Join(w.home, ".fedor", "bin", "fedor")
	w.adopt()
	w.mergeSetup()
	w.until("claiming", func() bool { return w.status().Instances[0].Claiming })
}

func (w *world) servicePID() string {
	files, _ := filepath.Glob(filepath.Join(w.tools, "*.pid"))
	if len(files) != 1 {
		w.t.Fatal(files)
	}
	return strings.TrimSpace(w.read(files[0]))
}

// The one command installs the release, connects the repository, and the
// machine then follows the releases without a person.
func TestInstallAndFollowTheReleases(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneBehaviour)
	w.publish("1.0.0", 72*time.Hour, nil)
	w.installed()
	if _, err := os.Stat(filepath.Join(w.home, ".agents", "skills", "dispatcher-setup", "SKILL.md")); err != nil {
		t.Fatal("the skills are missing", err)
	}
	w.publish("1.2.0", time.Hour, nil)
	w.publish("1.1.0", 48*time.Hour, nil)
	pid := w.servicePID()
	if out, code := w.fedor("autoupdate", "on"); code != 0 {
		t.Fatal(out)
	}
	w.until("the version after the delay", func() bool {
		out, _ := w.fedor("status")
		return strings.Contains(out, "version 1.1.0") && strings.Contains(out, "version 1.2.0 is installed after") && !strings.Contains(out, "switches")
	})
	if w.servicePID() != pid || !w.status().Instances[0].Running {
		t.Fatal("the service did not keep its place in the service manager")
	}
	w.openIssue(12, "Fix login", "Broken.", "go")
	w.until("the new version works", func() bool { return len(w.gh().list("pulls")) == 2 })
}

// A session that runs during the update ends in the new version.
func TestUpdateWithALiveSession(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "while [ ! -f \"$here/finish\" ]; do sleep 0.05; done\n"+doneBehaviour)
	w.publish("1.0.0", 72*time.Hour, nil)
	w.installed()
	w.openIssue(12, "Fix login", "Broken.", "go")
	w.until("the session", func() bool { return strings.Contains(w.read(filepath.Join(w.tools, "launches")), "task 1") })
	w.publish("1.1.0", time.Minute, nil)
	if out, code := w.fedor("update"); code != 0 || !strings.Contains(out, "uses 1.1.0 now") {
		t.Fatal(code, out)
	}
	w.ticks(3)
	w.write(filepath.Join(w.tools, "finish"), "")
	w.until("the result", func() bool { return len(w.gh().list("pulls")) == 2 })
	if launches := w.read(filepath.Join(w.tools, "launches")); strings.Count(launches, "task") != 1 {
		t.Fatal("a second session started", launches)
	}
	if out, code := w.fedor("update", "--back"); code != 0 || w.current() != "1.0.0" {
		t.Fatal(code, out)
	}
	w.ticks(3)
	if pulls := w.gh().list("pulls"); len(pulls) != 2 {
		t.Fatal("the result was published again")
	}
}

// broken answers the questions of an update, and ends when it has to work.
func broken(real string) string {
	return "#!/bin/sh\ncase \"$1\" in __update) exec '" + real + "' \"$@\";; esac\nexit 1\n"
}

func TestBrokenReleaseRollsBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "grep -q 'Slow work' .dispatch/prompt.md && while [ ! -f \"$here/finish\" ]; do sleep 0.05; done\n"+doneBehaviour)
	w.publish("1.0.0", 72*time.Hour, nil)
	w.installed()
	w.openIssue(13, "Quick work", "Broken.", "go")
	w.until("work for a person to merge", func() bool { return len(w.gh().list("pulls")) == 2 })
	w.openIssue(14, "Slow work", "Broken.", "go")
	w.until("a live session", func() bool { return strings.Contains(w.read(filepath.Join(w.tools, "launches")), "task 2") })
	w.publish("1.1.0", 48*time.Hour, broken)
	// The stand-in for the service manager starts nothing again by itself.
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan bool)
	go func() {
		for {
			select {
			case <-ctx.Done():
				done <- false
				return
			case <-time.After(100 * time.Millisecond):
			}
			if w.current() == "1.1.0" {
				// Meanwhile the session ends, and a person merges.
				w.write(filepath.Join(w.tools, "finish"), "")
				w.editGH(func(st ghState) {
					st.list("pulls")[1]["state"], st.list("pulls")[1]["mergedAt"] = "MERGED", "2026-01-01T00:00:00Z"
				})
				cmd := exec.CommandContext(ctx, w.bin, "daemon", "run", "--instance", filepath.Base(w.instance))
				cmd.Env = w.env()
				if _ = cmd.Run(); ctx.Err() != nil {
					// It started so late that it already was the old version.
					done <- true
					return
				}
			}
		}
	}()
	out, code := w.fedor("update")
	stop()
	if <-done {
		w.fedor("start")
	}
	if code == 0 || !strings.Contains(out, "started 3 times") || w.current() != "1.0.0" {
		t.Fatal(code, w.current(), out)
	}
	w.until("the service is back", func() bool { return w.status().Instances[0].Running })
	w.ticks(2)
	if out, _ := w.fedor("status"); !strings.Contains(out, "version 1.1.0 was not kept") {
		t.Fatal(out)
	}
	w.until("the result of the session is published", func() bool { return len(w.gh().list("pulls")) == 3 })
	w.until("the merged task ends", func() bool { return len(w.status().Instances[0].Tasks) == 1 })
	w.ticks(3)
	if launches := w.read(filepath.Join(w.tools, "launches")); strings.Count(launches, "task") != 2 || len(w.gh().list("pulls")) != 3 {
		t.Fatal("work was repeated", launches)
	}
}

// The process that switches is killed. The services finish the switch.
func TestKilledUpdateIsFinished(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneBehaviour)
	w.publish("1.0.0", 72*time.Hour, nil)
	w.installed()
	// The new version is slow to convert, so the switch is open for a while.
	w.publish("1.1.0", 48*time.Hour, func(real string) string {
		return "#!/bin/sh\n[ \"$2\" = convert ] && sleep 3\nexec '" + real + "' \"$@\"\n"
	})
	cmd := exec.Command(w.bin, "update")
	cmd.Dir, cmd.Env = w.checkout, w.env()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.until("the open switch", func() bool {
		return strings.Contains(w.read(filepath.Join(w.home, ".fedor", "machine", "update.json")), `"kept": true`)
	})
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Wait()
	// The service may have finished it already.
	if out, code := w.fedor("pause"); code != 0 && !strings.Contains(out, "switches from 1.0.0 to 1.1.0") {
		t.Fatal(code, out)
	}
	// The next start through the starter finishes it.
	w.until("one version", func() bool {
		out, code := w.fedor("pause")
		return code == 0 && strings.Contains(out, "paused")
	})
	if w.current() != "1.0.0" {
		t.Fatal(w.current())
	}
}

func TestInstallRefuses(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneBehaviour)
	w.publish("1.0.0", 72*time.Hour, nil)
	nothing := func(want string, wantCode int, args ...string) {
		t.Helper()
		out, code := w.install(w.checkout, args...)
		if code != wantCode || !strings.Contains(out, want) {
			t.Fatalf("%d, no %q in %s", code, want, out)
		}
		if _, err := os.Stat(filepath.Join(w.home, ".fedor")); err == nil {
			t.Fatal("something was installed")
		}
	}
	nothing("is one of", 2, "--config", "everything")
	w.editGH(func(st ghState) { st.list("releases")[0]["forged"] = true })
	nothing("does not confirm", 1)
	nothing(`"code":1`, 1, "--json")
	gh := filepath.Join(w.tools, "gh")
	if err := os.Rename(gh, gh+"-real"); err != nil {
		t.Fatal(err)
	}
	w.write(gh, "#!/bin/sh\nexit 1\n")
	nothing("gh auth login", 3)
}

// Elsewhere the command only installs Fedor, and running it again is safe.
func TestInstallOutsideACheckout(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneBehaviour)
	w.publish("1.0.0", 72*time.Hour, nil)
	for range 2 {
		out, code := w.install(w.home)
		if code != 0 || !strings.Contains(out, "not in a git checkout") || !strings.Contains(out, "cursor-cli") {
			t.Fatal(code, out)
		}
	}
	w.bin = filepath.Join(w.home, ".fedor", "bin", "fedor")
	if out, code := w.fedor("status"); code != 0 || !strings.Contains(out, "No instance exists") {
		t.Fatal(code, out)
	}
}

// The documents call the program fedor. After the one command, every shell of
// the person finds it by that name, also when the command ran twice.
func TestCommandIsFoundByItsName(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneBehaviour)
	w.publish("1.0.0", 72*time.Hour, nil)
	for _, name := range []string{"zsh", "bash", "fish", "sh"} {
		program, err := exec.LookPath(name)
		if err != nil {
			t.Logf("%s is not on this machine", name)
			continue
		}
		home := filepath.Join(w.home, name)
		if err := os.MkdirAll(home, 0o755); err != nil {
			t.Fatal(err)
		}
		env := []string{"HOME=" + home, "SHELL=" + program, "TERM=dumb"}
		for range 2 {
			script, err := os.Open(filepath.Join("..", "install.sh"))
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh")
			cmd.Dir, cmd.Env, cmd.Stdin = home, append(w.env(), env...), script
			out, err := cmd.CombinedOutput()
			_ = script.Close()
			if err != nil {
				t.Fatalf("%s: %v\n%s", name, err, out)
			}
		}
		starts := [][]string{{"-l", "-c"}, {"-l", "-i", "-c"}}
		if name == "zsh" || name == "fish" {
			starts = append(starts, []string{"-c"})
		}
		if name == "zsh" || name == "fish" || name == "bash" {
			starts = append(starts, []string{"-i", "-c"})
		}
		for _, flags := range starts {
			cmd := exec.Command(program, append(flags, "command -v fedor && fedor status")...)
			cmd.Dir, cmd.Env = home, append(env, "PATH=/usr/bin:/bin")
			out, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(out), filepath.Join(home, ".fedor", "bin", "fedor")) || !strings.Contains(string(out), "No instance exists") {
				t.Errorf("%s %v: %v\n%s", name, flags, err, out)
			}
		}
	}
}
