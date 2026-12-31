package diff

import (
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
)

func TestParseMultiFileDiffHunkLinesResemblingFileHeaders(t *testing.T) {
	const input = `--- a/first
+++ b/first
@@ -1 +1 @@
--- removed text
+++ added text
@@ -3 +3 @@
-before
+after
--- a/second
+++ b/second
@@ -1 +1 @@
-other
+change
`
	files, err := ParseMultiFileDiff([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %d", len(files))
	}
	if len(files[0].Hunks) != 2 {
		t.Fatalf("expected first file to have 2 hunks, got %d", len(files[0].Hunks))
	}
	if got, want := string(files[0].Hunks[0].Body), "--- removed text\n+++ added text\n"; got != want {
		t.Errorf("first hunk body = %q, want %q", got, want)
	}
	if files[1].OrigName != "a/second" || files[1].NewName != "b/second" || len(files[1].Hunks) != 1 {
		t.Errorf("expected the real second file and its hunk, got %+v", files[1])
	}
}

func TestReadQuotedFilename_Success(t *testing.T) {
	tests := []struct {
		input, value, remainder string
	}{
		{input: `""`, value: "", remainder: ""},
		{input: `"aaa"`, value: "aaa", remainder: ""},
		{input: `"aaa" bbb`, value: "aaa", remainder: " bbb"},
		{input: `"aaa" "bbb" ccc`, value: "aaa", remainder: ` "bbb" ccc`},
		{input: `"\""`, value: "\"", remainder: ""},
		{input: `"uh \"oh\""`, value: "uh \"oh\"", remainder: ""},
		{input: `"uh \\"oh\\""`, value: "uh \\", remainder: `oh\\""`},
		{input: `"uh \\\"oh\\\""`, value: "uh \\\"oh\\\"", remainder: ""},
	}
	for _, tc := range tests {
		value, remainder, err := readQuotedFilename(tc.input)
		if err != nil {
			t.Errorf("readQuotedFilename(`%s`): expected success, got '%s'", tc.input, err)
		} else if value != tc.value || remainder != tc.remainder {
			t.Errorf("readQuotedFilename(`%s`): expected `%s` and `%s`, got `%s` and `%s`", tc.input, tc.value, tc.remainder, value, remainder)
		}
	}
}

func TestReadQuotedFilename_Error(t *testing.T) {
	tests := []string{
		// Doesn't start with a quote
		``,
		`foo`,
		` "foo"`,
		// Missing end quote
		`"`,
		`"\"`,
		// "\x" is not a valid Go string literal escape
		`"\xxx"`,
	}
	for _, input := range tests {
		_, _, err := readQuotedFilename(input)
		if err == nil {
			t.Errorf("readQuotedFilename(`%s`): expected error", input)
		}
	}
}

func TestParseDiffGitArgs_Success(t *testing.T) {
	tests := []struct {
		input, first, second string
	}{
		{input: `aaa bbb`, first: "aaa", second: "bbb"},
		{input: `"aaa" bbb`, first: "aaa", second: "bbb"},
		{input: `aaa "bbb"`, first: "aaa", second: "bbb"},
		{input: `"aaa" "bbb"`, first: "aaa", second: "bbb"},
		{input: `1/a 2/z`, first: "1/a", second: "2/z"},
		{input: `1/hello world 2/hello world`, first: "1/hello world", second: "2/hello world"},
		{input: `old/hello world new/hello world`, first: "old/hello world", second: "new/hello world"},
		{input: `"new\nline" and spaces`, first: "new\nline", second: "and spaces"},
		{input: `a/existing file with spaces "b/new, complicated\nfilen\303\270me"`, first: "a/existing file with spaces", second: "b/new, complicated\nfilen\303\270me"},
	}
	for _, tc := range tests {
		first, second, success := parseDiffGitArgs(tc.input)
		if !success {
			t.Errorf("`diff --git %s`: expected success", tc.input)
		} else if first != tc.first || second != tc.second {
			t.Errorf("`diff --git %s`: expected `%s` and `%s`, got `%s` and `%s`", tc.input, tc.first, tc.second, first, second)
		}
	}
}

func TestParseDiffGitArgs_Unsuccessful(t *testing.T) {
	tests := []string{
		``,
		`hello_world.txt`,
		`word `,
		` word`,
		`"a/bad_quoting b/bad_quoting`,
		`a/bad_quoting "b/bad_quoting`,
		`a/bad_quoting b/bad_quoting"`,
		`"a/bad_quoting b/bad_quoting"`,
		`"a/bad""b/bad"`,
		`"a/bad" "b/bad" "c/bad"`,
		`a/bad "b/bad" "c/bad"`,
	}
	for _, input := range tests {
		first, second, success := parseDiffGitArgs(input)
		if success {
			t.Errorf("`diff --git %s`: expected unsuccessful; got `%s` and `%s`", input, first, second)
		}
	}
}

// Short, space-heavy args reach the ambiguous unquoted-with-spaces branch with a
// filename shorter than the "a/"/"b/" prefixes it is compared against. The syntax
// is valid but no filename can be extracted, so the function must return
// ("", "", true) rather than panicking on the prefix slice.
func TestParseDiffGitArgs_ShortAmbiguous(t *testing.T) {
	for _, input := range []string{`x  `, `a  `, `ab   `} {
		first, second, success := parseDiffGitArgs(input)
		if !success || first != "" || second != "" {
			t.Errorf("`diff --git %s`: expected (\"\", \"\", true), got (%q, %q, %v)", input, first, second, success)
		}
	}
}

func TestParseFileDiff_ShortAmbiguousDiffGitArgs(t *testing.T) {
	input := []byte("diff --git x  \ndeleted file mode 100644\nindex e69de29..0000000\n")
	fileDiff, err := ParseFileDiff(input)
	if err != nil {
		t.Fatalf("ParseFileDiff: expected success, got %s", err)
	}
	if fileDiff.OrigName != "" || fileDiff.NewName != "/dev/null" {
		t.Errorf("ParseFileDiff: expected empty original name and /dev/null new name, got %q and %q", fileDiff.OrigName, fileDiff.NewName)
	}
}

func TestInvalidNoNewlineMarker(t *testing.T) {
	const header = "--- a/f\n+++ b/f\n@@ -1 +1 @@\n"
	const marker = "\\ No newline at end of file\n"
	for _, body := range []string{marker, "-a\n" + marker + marker, "-a\n" + marker + "+b\n" + strings.Repeat(marker, 4)} {
		if _, err := ParseMultiFileDiff([]byte(header + body)); err == nil {
			t.Errorf("accepted misplaced marker in %q", body)
		}
	}
	for _, offset := range []int32{-1, 4} {
		if _, err := PrintHunks([]*Hunk{{Body: []byte("-a\n"), OrigNoNewlineAt: offset}}); err == nil {
			t.Errorf("accepted invalid offset %d", offset)
		}
	}
}

func TestMetadataPatchSignature(t *testing.T) {
	const patch = "diff --git a/f b/f\nold mode 100644\nnew mode 100755\n"
	r := NewMultiFileDiffReader(strings.NewReader(patch + "-- \n2.55.0\n"))
	fd, err := r.ReadFile()
	if err != nil || fd.OrigName != "a/f" || fd.NewName != "b/f" {
		t.Fatalf("mode change: %+v, %v", fd, err)
	}
	if got, err := PrintFileDiff(fd); err != nil || string(got) != patch {
		t.Fatalf("printed %q, %v", got, err)
	}
	if _, tail, err := r.ReadFileWithTrailingContent(); err != io.EOF || tail != "-- \n2.55.0" {
		t.Fatalf("trailing content %q, %v", tail, err)
	}
}

func TestMultiFileErrorPosition(t *testing.T) {
	const input = "--- a/f\r\n+++ b/f\r\n@@ -1 +1 @@\r\n-a\r\n+b\r\n--- a/g\r\n+++ b/g\r\n@@ broken"
	_, err := ParseMultiFileDiff([]byte(input))
	if pe, ok := err.(*ParseError); !ok || pe.Line != 8 || pe.Offset != int64(len(input)) {
		t.Fatalf("expected error at line 8, offset %d, got %v", len(input), err)
	}
}

func TestHunkLookaheadError(t *testing.T) {
	const input = "@@ -1 +1 @@\n-a\n+b\n--- a/g\n+++ b/g\n"
	r := NewHunksReader(io.MultiReader(strings.NewReader(input), iotest.ErrReader(io.ErrUnexpectedEOF)))
	if _, err := r.ReadHunk(); err != io.ErrUnexpectedEOF {
		t.Fatalf("lookahead error: %v", err)
	}
}

func TestFormatPatchSignature(t *testing.T) {
	for _, end := range []string{"\n", "\r\n"} {
		// The first "-- " is a deletion. The second introduces Git's signature.
		body := "-- " + end + "+first" + end
		input := "--- a/example" + end + "+++ b/example" + end + "@@ -1 +1 @@" + end +
			body + "-- " + end + "2.56.1" + end
		r := NewMultiFileDiffReaderOptions(strings.NewReader(input), ParseOptions{KeepCR: true})
		fd, _, err := r.ReadFileWithTrailingContent()
		if err != nil {
			t.Fatal(err)
		}
		if len(fd.Hunks) != 1 || string(fd.Hunks[0].Body) != body {
			t.Fatalf("expected a single hunk with body %q, got %+v", body, fd.Hunks)
		}
		if got := fd.Stat(); got != (Stat{Changed: 1}) {
			t.Fatalf("signature affected diff stats: %+v", got)
		}
		_, trailing, err := r.ReadFileWithTrailingContent()
		if err != io.EOF || trailing != "-- "+end+"2.56.1"+strings.TrimSuffix(end, "\n") {
			t.Fatalf("unexpected signature %q, error %v", trailing, err)
		}
	}
}

func TestBlankLineAfterCompletedHunk(t *testing.T) {
	for _, end := range []string{"\n", "\r\n"} {
		input := "commit 2222222" + end +
			"diff --git a/nonl.txt b/nonl.txt" + end +
			"--- a/nonl.txt" + end +
			"+++ b/nonl.txt" + end +
			"@@ -1 +1 @@" + end +
			"-one" + end +
			`\ No newline at end of file` + end +
			"+two" + end +
			`\ No newline at end of file` + end +
			end +
			"commit 1111111" + end +
			"diff --git a/ctx.txt b/ctx.txt" + end +
			"--- a/ctx.txt" + end +
			"+++ b/ctx.txt" + end +
			"@@ -1,2 +1,2 @@" + end +
			"-a" + end +
			"+b" + end +
			end +
			end

		fds, err := ParseMultiFileDiff([]byte(input))
		if err != nil {
			t.Fatalf("ParseMultiFileDiff: %v", err)
		}
		if len(fds) != 2 {
			t.Fatalf("expected 2 files, got %d", len(fds))
		}
		if got, want := string(fds[0].Hunks[0].Body), "-one\n+two"; got != want {
			t.Errorf("first hunk body = %q, want %q", got, want)
		}
		if got, want := string(fds[1].Hunks[0].Body), "-a\n+b\n\n"; got != want {
			t.Errorf("second hunk body = %q, want %q", got, want)
		}
	}
}

func TestHunkPositionIncludesSeparators(t *testing.T) {
	hunks, err := ParseHunks([]byte("@@ -1 +1 @@\n-a\n+b\n\n@@ -5 +5 @@\n-c\n+d\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(hunks) != 2 || hunks[1].StartPosition != 5 {
		t.Fatalf("expected second hunk at line 5, got %+v", hunks)
	}
}

func TestBlankLineAfterCompletedHunkKeepsParsing(t *testing.T) {
	tests := []struct {
		name, input string
		want        []string
	}{
		{"at the end", "@@ -1 +1 @@\n-a\n+b\n\n", []string{"-a\n+b\n"}},
		{"before another hunk", "@@ -1 +1 @@\n-a\n+b\n\n@@ -5 +5 @@\n-c\n+d\n", []string{"-a\n+b\n", "-c\n+d\n"}},
		{"counts in the header are too small", "@@ -1 +1 @@\n-a\n+b\n\n c\n", []string{"-a\n+b\n\n c\n"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			hunks, err := ParseHunks([]byte(test.input))
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, hunk := range hunks {
				got = append(got, string(hunk.Body))
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestBlankContextKeepCR(t *testing.T) {
	// A blank context line without its leading space still counts toward
	// both ranges. A blank separator between complete hunks does not.
	const body = "-one\r\n+ONE\r\n\r\n-two\r\n+TWO\r\n"
	const input = "--- a/f\r\n+++ b/f\r\n@@ -1,3 +1,3 @@\r\n" + body +
		"\r\n@@ -7 +7 @@\r\n-three\r\n+THREE\r\n"
	files, err := ParseMultiFileDiffOptions([]byte(input), ParseOptions{KeepCR: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("got %d files, want 1", len(files))
	}
	if len(files[0].Hunks) != 2 {
		t.Fatalf("got %d hunks, want 2", len(files[0].Hunks))
	}
	if got := string(files[0].Hunks[0].Body); got != body {
		t.Fatalf("got %q, want %q", got, body)
	}
	if got := files[0].Hunks[1].StartPosition; got != 8 {
		t.Errorf("second hunk starts at %d, want 8", got)
	}
	reverse, err := ReverseFileDiff(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(reverse.Hunks[0].Body), "-ONE\r\n+one\r\n\r\n-TWO\r\n+two\r\n"; got != want {
		t.Errorf("reversed body = %q, want %q", got, want)
	}
}

func TestKeepCRMixedBlankLinesAfterShortRanges(t *testing.T) {
	const body = "-a\r\n+b\r\n\r\n\n c\r\n"
	hunks, err := ParseHunksOptions([]byte("@@ -1 +1 @@\r\n"+body), ParseOptions{KeepCR: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(hunks[0].Body); got != body {
		t.Errorf("got %q, want %q", got, body)
	}
}
