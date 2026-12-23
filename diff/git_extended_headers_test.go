package diff

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

func TestParseFileDiffPreservesCRLFGitExtendedHeaders(t *testing.T) {
	input := []byte("diff --git a/old name b/new name\r\nsimilarity index 100%\r\nrename from old name\r\nrename to new name\r\n")
	wantExtended := []string{
		"diff --git a/old name b/new name\r",
		"similarity index 100%\r",
		"rename from old name\r",
		"rename to new name\r",
	}

	fd, err := ParseFileDiffOptions(input, ParseOptions{KeepCR: true})
	if err != nil {
		t.Fatal(err)
	}
	if fd.OrigName != "a/old name" || fd.NewName != "b/new name" {
		t.Errorf("got names %q -> %q", fd.OrigName, fd.NewName)
	}
	if !reflect.DeepEqual(fd.Extended, wantExtended) {
		t.Errorf("extended headers changed:\nwant: %q\n got: %q", wantExtended, fd.Extended)
	}
}

func TestHandleEmptyRejectsMalformedGitExtendedHeaders(t *testing.T) {
	tests := []struct {
		name     string
		extended []string
	}{
		{name: "empty"},
		{name: "non-git", extended: []string{"diff --ruN a/f b/f", "old mode 100644", "new mode 100755"}},
		{name: "reversed mode pair", extended: []string{"diff --git a/f b/f", "new mode 100755", "old mode 100644"}},
		{name: "copy prefixes missing spaces", extended: []string{"diff --git a/f b/g", "similarity index 100%", "copy from", "copy to"}},
		{name: "unknown extra header", extended: []string{"diff --git a/f b/f", "old mode 100644", "new mode 100755", "x-header value"}},
		{name: "unknown instead of index", extended: []string{"diff --git a/f b/f", "old mode 100644", "new mode 100755", "unknown", "Binary files a/f and b/f differ"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fd := &FileDiff{Extended: test.extended}
			if handleEmpty(fd) {
				t.Fatal("handleEmpty accepted malformed headers")
			}
			if fd.OrigName != "" || fd.NewName != "" {
				t.Errorf("handleEmpty changed names to %q -> %q", fd.OrigName, fd.NewName)
			}
		})
	}
}

func TestMalformedGitExtendedHeadersStillReturnOriginalParseError(t *testing.T) {
	input := []byte("diff --git a/f b/f\nold mode 100644\nunknown header\n")
	r := NewFileDiffReader(bytes.NewReader(input))
	fd, err := r.ReadAllHeaders()
	var parseErr *ParseError
	if !errors.As(err, &parseErr) || parseErr.Err != ErrExtendedHeadersEOF {
		t.Fatalf("got error %v, want ErrExtendedHeadersEOF", err)
	}
	wantExtended := []string{"diff --git a/f b/f", "old mode 100644", "unknown header"}
	if !reflect.DeepEqual(fd.Extended, wantExtended) {
		t.Errorf("extended headers changed:\nwant: %q\n got: %q", wantExtended, fd.Extended)
	}
}

func TestParseFileDiffWithoutPrefixWithSpaces(t *testing.T) {
	tests := []struct {
		name             string
		oldName, newName string
		modeHeaders      string
	}{
		{name: "multi-letter directory", oldName: "docs/first draft.txt", newName: "docs/final draft.txt"},
		// The leading "a/" and "b/" look like Git prefixes but are part of the paths.
		{name: "one-letter directory", oldName: "a/x y.txt", newName: "b/x z.txt"},
		{name: "mode change", oldName: "m/old name.sh", newName: "m/new name.sh", modeHeaders: "old mode 100644\nnew mode 100755\n"},
	}
	for _, test := range tests {
		for _, op := range []string{"rename", "copy"} {
			t.Run(test.name+"/"+op, func(t *testing.T) {
				input := []byte("diff --git " + test.oldName + " " + test.newName + "\n" +
					test.modeHeaders +
					"similarity index 100%\n" +
					op + " from " + test.oldName + "\n" +
					op + " to " + test.newName + "\n")
				fd, err := ParseFileDiff(input)
				if err != nil {
					t.Fatal(err)
				}
				if fd.OrigName != test.oldName || fd.NewName != test.newName {
					t.Errorf("got names %q -> %q, want %q -> %q", fd.OrigName, fd.NewName, test.oldName, test.newName)
				}
				printed, err := PrintFileDiff(fd)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(printed, input) {
					t.Errorf("printed %q, want %q", printed, input)
				}
			})
		}
	}
}

func TestBinaryGitLog(t *testing.T) {
	const entry = "commit 1234567\n\n    edit\n\ndiff --git a/f b/f\nindex 123..456 100644\nBinary files a/f and b/f differ\n"
	input := []byte(entry + "\n" + entry)
	files, err := ParseMultiFileDiff(input)
	if err != nil || len(files) != 2 {
		t.Fatalf("got %d files, err %v", len(files), err)
	}
	for _, fd := range files {
		if fd.OrigName != "a/f" || fd.NewName != "b/f" || fd.Extended[0] != "commit 1234567" {
			t.Fatalf("unexpected file: %+v", fd)
		}
		rev, err := ReverseFileDiff(fd)
		if err != nil || rev.Extended[5] != "index 456..123 100644" {
			t.Fatalf("reverse: %+v, err %v", rev, err)
		}
	}
	if got, err := PrintMultiFileDiff(files); err != nil || !bytes.Equal(got, input) {
		t.Fatalf("printed %q, err %v", got, err)
	}
}

func TestParseMultiFileDiffBinaryWithRenameOrModeChange(t *testing.T) {
	const (
		mode     = "old mode 100644\nnew mode 100755\n"
		textFile = "diff --git a/z.txt b/z.txt\nindex b680253..00989b9 100644\n--- a/z.txt\n+++ b/z.txt\n@@ -1,1 +1,2 @@\n z\n+q\n"
	)
	headers := []struct {
		name, newName, headers string
	}{
		{"mode", "b/a.dat", mode},
		{"rewrite", "b/a.dat", "dissimilarity index 100%\n"},
		{"mode and rewrite", "b/a.dat", mode + "dissimilarity index 100%\n"},
		{"rename", "b/b.dat", "similarity index 95%\nrename from a.dat\nrename to b.dat\n"},
		{"mode and rename", "b/b.dat", mode + "similarity index 95%\nrename from a.dat\nrename to b.dat\n"},
		{"copy", "b/b.dat", "similarity index 95%\ncopy from a.dat\ncopy to b.dat\n"},
		{"mode and copy", "b/b.dat", mode + "similarity index 95%\ncopy from a.dat\ncopy to b.dat\n"},
	}
	for _, h := range headers {
		binary := "diff --git a/a.dat " + h.newName + "\n" + h.headers + "index 8e14b49..31b5790\n"
		for kind, change := range map[string]string{
			"files": "Binary files a/a.dat and " + h.newName + " differ\n",
			"patch": "GIT binary patch\ndelta 9\nQcmcb?a+7641QTN*021*7761SM\n\ndelta 7\nOcmcb~a)V_<1QP%a7y`rq\n\n",
		} {
			want := [2]string{"a/a.dat", h.newName}
			text := [2]string{"a/z.txt", "b/z.txt"}
			for _, test := range []struct {
				position, input string
				want            [][2]string
			}{
				{"only", binary + change, [][2]string{want}},
				{"last", textFile + binary + change, [][2]string{text, want}},
				{"first", binary + change + textFile, [][2]string{want, text}},
			} {
				t.Run(h.name+"/"+kind+"/"+test.position, func(t *testing.T) {
					fds, err := ParseMultiFileDiff([]byte(test.input))
					if err != nil {
						t.Fatal(err)
					}
					var got [][2]string
					for _, fd := range fds {
						got = append(got, [2]string{fd.OrigName, fd.NewName})
					}
					if !reflect.DeepEqual(got, test.want) {
						t.Errorf("got names %q, want %q", got, test.want)
					}
					printed, err := PrintMultiFileDiff(fds)
					if err != nil {
						t.Fatal(err)
					}
					if string(printed) != test.input {
						t.Errorf("printed %q, want %q", printed, test.input)
					}
				})
			}
		}
	}
}
