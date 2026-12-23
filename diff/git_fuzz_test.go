package diff

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func newFuzzGit(t *testing.T, dir string) func([]byte, ...string) []byte {
	t.Helper()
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
	git(nil, "init", "-q")
	return git
}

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
		git := newFuzzGit(t, dir)
		name := "file\u00a0"
		if changeMode {
			name = "executable file"
		}
		path := filepath.Join(dir, name)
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

// FuzzGitTreeRoundTrip builds trees directly so even symlinks stay in Git's
// object database. Applying to the index checks paths, modes and contents.
func FuzzGitTreeRoundTrip(f *testing.F) {
	const (
		rename = uint8(iota)
		copyFile
		add
		remove
		toLink
		fromLink
		multi
		modeOnly
		operations
	)
	f.Add(rename, "source\n", true)
	f.Add(copyFile, "source\n", false)
	f.Add(add, "", true)
	f.Add(remove, "old\x00data", false)
	f.Add(toLink, "regular\n", false)
	f.Add(fromLink, "regular", true)
	f.Add(multi, "lines\r\n-- \n", true)
	f.Add(modeOnly, "unchanged", false)
	f.Add(modeOnly, "unchanged", true)
	f.Fuzz(func(t *testing.T, op uint8, data string, envelope bool) {
		if len(data) > 64<<10 {
			return
		}
		git := newFuzzGit(t, t.TempDir())
		entry := func(mode, name, content string) string {
			blob := strings.TrimSpace(string(git([]byte(content), "hash-object", "-w", "--stdin")))
			return mode + " blob " + blob + "\t" + name + "\n"
		}
		var before, after string
		op %= operations
		switch op {
		case rename, copyFile:
			// Git may skip rename detection for empty blobs.
			before = entry("100644", "old name", "source\n"+data)
			after = entry("100644", "new name", "source\n"+data)
			if op == copyFile {
				after += before
			}
		case add:
			after = entry("100644", "added", data)
		case remove:
			before = entry("100755", "removed", data)
		case toLink, fromLink:
			before = entry("100644", "file", data)
			after = entry("120000", "file", "target")
			if op == fromLink {
				before, after = after, before
			}
		case multi:
			before = entry("100644", "file", "old\n")
			after = entry("100755", "file", data) + entry("100644", "other", "new\n"+data)
		case modeOnly:
			before = entry("100644", "a b", data)
			after = entry("100755", "a b", data)
		}
		base := strings.TrimSpace(string(git([]byte(before), "mktree")))
		next := strings.TrimSpace(string(git([]byte(after), "mktree")))
		// Only detect exact copies so fuzzed contents cannot turn an add into a copy.
		args := []string{"--binary", "-C100%", "--find-copies-harder"}
		var patch []byte
		if envelope {
			commit := func(tree string, parents ...string) string {
				args := []string{"-c", "user.name=Test", "-c", "user.email=test@example.org", "commit-tree", tree, "-m", "change"}
				return strings.TrimSpace(string(git(nil, append(args, parents...)...)))
			}
			head := commit(next, "-p", commit(base))
			patch = git(nil, append([]string{"format-patch", "--stdout", "--signature=test", "-1", head}, args...)...)
		} else {
			patch = git(nil, append([]string{"diff", "--src-prefix=base/", "--dst-prefix=feature/", base, next}, args...)...)
		}
		files, err := ParseMultiFileDiffOptions(patch, ParseOptions{KeepCR: true})
		if err != nil || len(files) == 0 {
			t.Fatalf("parsed %d files, err %v: %q", len(files), err, patch)
		}
		for _, file := range files {
			if file.OrigName == "" || file.NewName == "" {
				t.Fatalf("missing path in %+v", file)
			}
		}
		check := func(files []*FileDiff, want string) {
			t.Helper()
			printed, err := PrintMultiFileDiff(files)
			if err != nil {
				t.Fatal(err)
			}
			git(printed, "apply", "--cached", "--whitespace=nowarn")
			if got := strings.TrimSpace(string(git(nil, "write-tree"))); got != want {
				t.Fatalf("got tree %s, want %s after applying %q", got, want, printed)
			}
		}
		git(nil, "read-tree", base)
		check(files, next)
		reverse, err := ReverseMultiFileDiff(files)
		if op == copyFile {
			if err != ErrCannotReverseCopy {
				t.Fatalf("reverse copy: got %v, want ErrCannotReverseCopy: %q", err, patch)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		check(reverse, base)
	})
}
