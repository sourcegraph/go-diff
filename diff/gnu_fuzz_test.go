package diff

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func gnuTool(f *testing.F, name string) string {
	f.Helper()
	for _, tool := range []string{name, "g" + name} {
		if out, err := exec.Command(tool, "--version").Output(); err == nil && bytes.Contains(out, []byte("GNU")) {
			return tool
		}
	}
	f.Skipf("GNU %s not installed", name)
	return ""
}

// FuzzGNURoundTrip uses GNU diff's timestamped unified format and checks
// the bytes GNU patch produces in each direction, without Git's metadata.
func FuzzGNURoundTrip(f *testing.F) {
	diff, patch := gnuTool(f, "diff"), gnuTool(f, "patch")
	f.Add("one", "two", uint8(3))
	f.Add("", "a\r\nb\r\n", uint8(0))
	f.Add("a\x00b", "", uint8(1))
	f.Add("-- old\na\nb\nc\nlast\n", "++ new\na\nb\nc\nend", uint8(1))
	f.Fuzz(func(t *testing.T, before, after string, context uint8) {
		if before == after || len(before)+len(after) > 64<<10 {
			return
		}
		dir := t.TempDir()
		for name, data := range map[string]string{"before": before, "after": after} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command(diff, "-a", "-U", strconv.Itoa(int(context)), "before", "after")
		cmd.Dir = dir
		cmd.Env = []string{"LC_ALL=C", "TZ=UTC"}
		raw, err := cmd.Output()
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
			t.Fatalf("expected diff exit status 1, got %v", err)
		}
		fd, err := ParseFileDiffOptions(raw, ParseOptions{KeepCR: true})
		if err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
		check := func(fd *FileDiff, input, want string) {
			t.Helper()
			printed, err := PrintFileDiff(fd)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(patch, "--force", "--binary", "--fuzz=0", "--output=-", input)
			cmd.Dir = dir
			cmd.Stdin = bytes.NewReader(printed)
			got, err := cmd.Output()
			if err != nil || string(got) != want {
				t.Fatalf("applying %q to %s: got %q, want %q, err %v", printed, input, got, want, err)
			}
		}
		check(fd, "before", after)
		reverse, err := ReverseFileDiff(fd)
		if err != nil {
			t.Fatal(err)
		}
		check(reverse, "after", before)
	})
}
