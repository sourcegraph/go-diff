package diff

import (
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestReadLine(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{
			name:  "empty",
			input: "",
			want:  []string{},
		},
		{
			name:  "single_line",
			input: "@@ -0,0 +1,62 @@",
			want:  []string{"@@ -0,0 +1,62 @@"},
		},
		{
			name:  "single_lf_terminated_line",
			input: "@@ -0,0 +1,62 @@\n",
			want:  []string{"@@ -0,0 +1,62 @@"},
		},
		{
			name:  "single_crlf_terminated_line",
			input: "@@ -0,0 +1,62 @@\r\n",
			want:  []string{"@@ -0,0 +1,62 @@"},
		},
		{
			name: "multi_line",
			input: `diff --git a/test.go b/test.go
new file mode 100644
index 0000000..3be2928`,
			want: []string{
				"diff --git a/test.go b/test.go",
				"new file mode 100644",
				"index 0000000..3be2928",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			in := newLineReaderOptions(strings.NewReader(test.input), ParseOptions{})
			out := []string{}
			for {
				l, err := in.readLine()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, string(l))
			}
			if !reflect.DeepEqual(test.want, out) {
				t.Errorf("read lines not equal: want %v, got %v", test.want, out)
			}
		})
	}
}

func TestLineReader_ReadLine(t *testing.T) {
	input := `diff --git a/test.go b/test.go
new file mode 100644
index 0000000..3be2928


`

	in := newLineReaderOptions(strings.NewReader(input), ParseOptions{})
	out := []string{}
	for i := 0; i < 4; i++ {
		l, err := in.readLine()
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(l))
	}

	wantOut := strings.Split(input, "\n")[0:4]
	if !reflect.DeepEqual(wantOut, out) {
		t.Errorf("read lines not equal: want %v, got %v", wantOut, out)
	}

	_, err := in.readLine()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.peek(0); err != io.EOF {
		t.Fatalf("expected EOF after final line: %v", err)
	}
	_, err = in.readLine()
	if err != io.EOF {
		t.Fatalf("readLine did not return io.EOF: %s", err)
	}
}

func TestLineReader_NextLine(t *testing.T) {
	input := `aaa rest of line
bbbrest of line
ccc rest of line`

	in := newLineReaderOptions(strings.NewReader(input), ParseOptions{})

	type assertion struct {
		prefix string
		want   bool
	}

	testsPerReadLine := []struct {
		nextLine        []assertion
		nextNextLine    []assertion
		wantReadLineErr error
	}{
		{
			nextLine: []assertion{
				{prefix: "a", want: true},
				{prefix: "aa", want: true},
				{prefix: "aaa", want: true},
				{prefix: "bbb", want: false},
				{prefix: "ccc", want: false},
			},
			nextNextLine: []assertion{
				{prefix: "aaa", want: false},
				{prefix: "bbb", want: true},
				{prefix: "ccc", want: false},
			},
		},
		{
			nextLine: []assertion{
				{prefix: "aaa", want: false},
				{prefix: "bbb", want: true},
				{prefix: "ccc", want: false},
			},
			nextNextLine: []assertion{
				{prefix: "aaa", want: false},
				{prefix: "bbb", want: false},
				{prefix: "ccc", want: true},
			},
		},
		{
			nextLine: []assertion{
				{prefix: "aaa", want: false},
				{prefix: "bbb", want: false},
				{prefix: "ccc", want: true},
				{prefix: "ddd", want: false},
			},
			nextNextLine: []assertion{
				{prefix: "aaa", want: false},
				{prefix: "bbb", want: false},
				{prefix: "ccc", want: false},
				{prefix: "ddd", want: false},
			},
		},
		{
			nextLine: []assertion{
				{prefix: "aaa", want: false},
				{prefix: "bbb", want: false},
				{prefix: "ccc", want: false},
				{prefix: "ddd", want: false},
			},
			nextNextLine: []assertion{
				{prefix: "aaa", want: false},
				{prefix: "bbb", want: false},
				{prefix: "ccc", want: false},
				{prefix: "ddd", want: false},
			},
			wantReadLineErr: io.EOF,
		},
	}

	for _, tc := range testsPerReadLine {
		for _, assert := range tc.nextLine {
			got, err := in.hasPrefix(0, assert.prefix)
			if err != nil {
				t.Fatalf("nextLineStartsWith returned unexpected error: %s", err)
			}

			if got != assert.want {
				t.Fatalf("unexpected result for prefix %q. got=%t, want=%t", assert.prefix, got, assert.want)
			}
		}

		for _, assert := range tc.nextNextLine {
			got, err := in.hasPrefix(1, assert.prefix)
			if err != nil {
				t.Fatalf("nextLineStartsWith returned unexpected error: %s", err)
			}

			if got != assert.want {
				t.Fatalf("unexpected result for prefix %q. got=%t, want=%t", assert.prefix, got, assert.want)
			}
		}

		_, err := in.readLine()
		if err != tc.wantReadLineErr {
			t.Fatalf("readLine returned unexpected error. got=%s, want=%s", err, tc.wantReadLineErr)
		}

	}
}

func TestReadLine_KeepCR(t *testing.T) {
	input := "line1\r\nline2\r\n"
	in := newLineReaderOptions(strings.NewReader(input), ParseOptions{KeepCR: true})

	l, err := in.readLine()
	if err != nil {
		t.Fatal(err)
	}
	if string(l) != "line1\r" {
		t.Errorf("expected line1\\r, got %q", string(l))
	}

	l, err = in.readLine()
	if err != nil {
		t.Fatal(err)
	}
	if string(l) != "line2\r" {
		t.Errorf("expected line2\\r, got %q", string(l))
	}
}

func TestParseSkipsUTF8BOM(t *testing.T) {
	const body = "--- a\t2009-10-11 15:12:20.000000000 -0700\n+++ b\t2009-10-11 15:12:30.000000000 -0700\n@@ -1,2 +1,2 @@\n-x\n+y\n z\n"
	for _, in := range []string{body, "diff --git a/a b/b\nindex 1..2 100644\n" + body} {
		want, err := ParseMultiFileDiff([]byte(in))
		if err != nil || len(want) != 1 {
			t.Fatalf("without BOM: got %d files, err %v", len(want), err)
		}
		got, err := ParseMultiFileDiff([]byte("\xef\xbb\xbf" + in))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("BOM-prefixed diff parsed differently:\n got %+v\nwant %+v", got, want)
		}
		fd, err := ParseFileDiff([]byte("\xef\xbb\xbf" + in))
		if err != nil || fd.NewName != want[0].NewName {
			t.Errorf("ParseFileDiff with BOM: %+v, %v", fd, err)
		}
	}

	hunks, err := ParseHunks([]byte("\xef\xbb\xbf@@ -1 +1 @@\n-x\n+y\n"))
	if err != nil || len(hunks) != 1 || string(hunks[0].Body) != "-x\n+y\n" {
		t.Errorf("ParseHunks with BOM: %+v, %v", hunks, err)
	}
}
