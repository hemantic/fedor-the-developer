package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The system itself reads the file, where it can.
func TestSystemReadsTheAgentFile(t *testing.T) {
	t.Parallel()
	lint, err := exec.LookPath("plutil")
	if err != nil {
		t.Skip("only macOS has plutil")
	}
	path := filepath.Join(t.TempDir(), "agent.plist")
	text := launchdText(Spec{Name: "example-app-1", Program: "/a & b/<fedor>", Args: []string{"daemon", "run"}, Checkout: "/tmp/it's here", Path: "/bin", Log: "/tmp/log"})
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, check := range [][2]string{{"Label", "com.fedor-the-developer.example-app-1"}, {"ProgramArguments.0", "/a & b/<fedor>"}, {"AbandonProcessGroup", "true"}, {"KeepAlive", "true"}} {
		out, err := exec.Command(lint, "-extract", check[0], "raw", "-o", "-", path).CombinedOutput()
		if err != nil || string(out) != check[1]+"\n" {
			t.Errorf("%s: %q %v", check[0], out, err)
		}
	}
}
