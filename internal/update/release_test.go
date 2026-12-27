package update

import "testing"

func TestArchive(t *testing.T) {
	t.Parallel()
	for arch, want := range map[string]string{"amd64": "fedor_linux_x64.tar.gz", "x64": "fedor_linux_x64.tar.gz", "arm64": "fedor_linux_arm64.tar.gz"} {
		if got := Archive("linux", arch); got != want {
			t.Fatal(got)
		}
	}
}
