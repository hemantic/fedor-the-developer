package defaults

import "testing"

func TestFSHasDefaults(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"SDLC.md", "process.json", "project.json", "ingress.json", "service.json", "harness.json", "instance-ingress.json"} {
		data, err := FS.ReadFile(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(data) == 0 {
			t.Fatalf("%s is empty", name)
		}
	}
}
