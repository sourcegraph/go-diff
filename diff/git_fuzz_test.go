package diff

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// FuzzGitRoundTrip compares the resulting files, since equivalent patches
// can differ in whitespace, quoting and hunk header formatting.
func FuzzGitRoundTrip(f *testing.F) {
	f.Add("one", "two", false)
	f.Add("-- old\n\nend", "++ new\n\nend", true)
	f.Add("", "a\r\nb\r\n", false)
	f.Add("a\x00b", "c\x00d", true)
	f.Add(strings.Repeat("a\x00", 512), strings.Repeat("b\x00", 512), true)
	f.Fuzz(func(t *testing.T, before, after string, changeMode bool) {
		if before == after || len(before)+len(after) > 64<<10 {
			return
		}
		dir := t.TempDir()
		git := func(input []byte, args ...string) []byte {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			cmd.Env = []string{"LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
			cmd.Stdin = bytes.NewReader(input)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("git %v: %v: %s", args, err, stderr.String())
			}
			return out
		}
		name := "file\u00a0"
		if changeMode {
			name = "executable file"
		}
		path := filepath.Join(dir, name)
		git(nil, "init", "-q")
		if err := os.WriteFile(path, []byte(before), 0600); err != nil {
			t.Fatal(err)
		}
		git(nil, "add", name)
		if changeMode {
			git(nil, "update-index", "--chmod=+x", name)
		}
		if err := os.WriteFile(path, []byte(after), 0600); err != nil {
			t.Fatal(err)
		}
		patch := git(nil, "-c", "core.quotePath=false", "-c", "core.fileMode=true", "diff", "--binary", "-B")
		files, err := ParseMultiFileDiffOptions(patch, ParseOptions{KeepCR: true})
		if err != nil || len(files) != 1 {
			t.Fatalf("parsed %d files, err %v: %q", len(files), err, patch)
		}
		if files[0].OrigName != "a/"+name || files[0].NewName != "b/"+name {
			t.Fatalf("unexpected names %q -> %q", files[0].OrigName, files[0].NewName)
		}
		check := func(fd *FileDiff, want string, executable bool) {
			t.Helper()
			printed, err := PrintFileDiff(fd)
			if err != nil {
				t.Fatal(err)
			}
			git(printed, "apply", "--cached", "--whitespace=nowarn")
			if got := git(nil, "show", ":"+name); string(got) != want {
				t.Fatalf("got %q, want %q after applying %q", got, want, printed)
			}
			if mode := git(nil, "ls-files", "--stage"); bytes.HasPrefix(mode, []byte("100755 ")) != executable {
				t.Fatalf("unexpected mode: %s after applying %q", mode, printed)
			}
		}
		check(files[0], after, false)
		reverse, err := ReverseFileDiff(files[0])
		if err != nil {
			t.Fatal(err)
		}
		check(reverse, before, changeMode)
	})
}
