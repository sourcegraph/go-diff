package diff

import "testing"

func parseDiffGitArgs(args string) (string, string, bool) {
	first, second, valid := splitDiffGitArgs(args, nil, "", "")
	return first.name, second.name, valid
}

func TestUnresolvedGitPathsPreserveHeaders(t *testing.T) {
	const input = "diff --git one two three\nold mode 100644\nnew mode 100755\n"
	fd, err := ParseFileDiff([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := PrintFileDiff(fd); err != nil || string(got) != input {
		t.Fatalf("printed %q, %v", got, err)
	}
}

func TestGitPathBoundaries(t *testing.T) {
	const mode = "old mode 100644\nnew mode 100755\n"
	for _, tc := range []struct {
		name, first, second, metadata string
	}{
		{"rename", "abc", "def/g zzz zzz/g", "similarity index 100%\nrename from abc\nrename to def/g zzz zzz/g\n"},
		{"copy", "abc", "def/g zzz zzz/g", "similarity index 100%\ncopy from abc\ncopy to def/g zzz zzz/g\n"},
		{"unequal prefixes", "base/a b", "feature/a b", mode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := "diff --git " + tc.first + " " + tc.second + "\n" + tc.metadata
			fd, err := ParseFileDiff([]byte(input))
			if err != nil {
				t.Fatal(err)
			}
			if fd.OrigName != tc.first || fd.NewName != tc.second {
				t.Errorf("parsed %q -> %q, want %q -> %q", fd.OrigName, fd.NewName, tc.first, tc.second)
			}
			if tc.name == "copy" {
				return // Copies cannot be reversed.
			}
			// The extended headers alone should suffice in either direction.
			for _, want := range []string{"diff --git " + tc.second + " " + tc.first, fd.Extended[0]} {
				fd, err = ReverseFileDiff(&FileDiff{Extended: fd.Extended})
				if err != nil {
					t.Fatal(err)
				}
				if fd.Extended[0] != want {
					t.Errorf("reversed header = %q, want %q", fd.Extended[0], want)
				}
			}
		})
	}
}

func TestGitQuotedPathRawBytes(t *testing.T) {
	// core.quotePath=false leaves high bytes literal even when Git escapes a tab.
	const first, second = "\"a/bad\xff\\t\"", "\"b/bad\xff\\t\""
	for _, body := range []string{
		"old mode 100644\nnew mode 100755\n",
		"--- " + first + "\n+++ " + second + "\n@@ -1 +1 @@\n-old\n+new\n",
	} {
		fd, err := ParseFileDiff([]byte("diff --git " + first + " " + second + "\n" + body))
		if err != nil {
			t.Fatal(err)
		}
		if fd.OrigName != "a/bad\xff\t" || fd.NewName != "b/bad\xff\t" {
			t.Errorf("parsed %q -> %q", fd.OrigName, fd.NewName)
		}
		rev, err := ReverseFileDiff(fd)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := rev.Extended[0], "diff --git "+second+" "+first; got != want {
			t.Errorf("reversed header = %q, want %q", got, want)
		}
	}
}
