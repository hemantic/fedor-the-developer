package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func unitFile(t *testing.T, m Manager, dir, name, text string) {
	t.Helper()
	path := filepath.Join(m.UserHome, dir, name)
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(text), 0o644))
}

func TestOldAgents(t *testing.T) {
	t.Parallel()
	m, fake := newManager(t, darwin)
	dir := filepath.Join("Library", "LaunchAgents")
	unitFile(t, m, dir, "a.plist", "<key>Label</key>\n\t<string>com.app.dispatch</string>\n<key>FEDOR_REPO_ROOT</key>\n\t\t<string>/work/a &amp; b</string>")
	unitFile(t, m, dir, "b.plist", "<key>Label</key><string>com.other</string>")
	unitFile(t, m, dir, "c.plist", launchdText(spec()))
	if found := m.OldServices(context.Background()); len(found) != 0 {
		t.Fatalf("a stopped service was reported: %+v", found)
	}
	fake.loaded = true
	found := m.OldServices(context.Background())
	want := Old{Name: "com.app.dispatch", Checkout: "/work/a & b", Stop: "launchctl disable gui/501/com.app.dispatch && launchctl bootout gui/501/com.app.dispatch"}
	if len(found) != 1 || found[0] != want {
		t.Fatalf("%+v", found)
	}
	if unescape("&broken") != "&broken" {
		t.Fatal("a broken value is kept as it is")
	}
}

func TestOldUnits(t *testing.T) {
	t.Parallel()
	m, fake := newManager(t, linux)
	dir := filepath.Join(".config", "systemd", "user")
	unitFile(t, m, dir, "fedor-app.service", "[Service]\nEnvironment=FEDOR_REPO_ROOT=\"/work/app\"\nEnvironment=PATH=\"/bin\"\n")
	unitFile(t, m, dir, "new.service", systemdText(spec()))
	for fail, want := range map[string]string{"": "fedor-app.service", "fedor-app.service": "fedor-app.timer", "is-active": ""} {
		fake.fail = fail
		found := m.OldServices(context.Background())
		if want == "" && len(found) == 0 {
			continue
		}
		if len(found) != 1 || found[0].Name != want || found[0].Checkout != "/work/app" || found[0].Stop != "systemctl --user disable --now "+want {
			t.Fatalf("%q: %+v", fail, found)
		}
	}
}
