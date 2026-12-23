package diff

import "testing"

// FuzzParseMultiFileDiff also exercises inputs that Git would never generate.
// A successful parse must be printable, including after a successful reversal.
func FuzzParseMultiFileDiff(f *testing.F) {
	f.Add([]byte("--- a/f\n+++ b/f\n@@ -1 +1 @@\n-a\n+ b\n"))
	f.Add([]byte("diff --git a/f b/f\nold mode 100644\nnew mode 100755\n"))
	f.Add([]byte("--- a/f\n+++ b/f\n@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b\n\\ No newline at end of file\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		files, err := ParseMultiFileDiff(data)
		if err != nil {
			return
		}
		if _, err := PrintMultiFileDiff(files); err != nil {
			t.Fatal(err)
		}
		if reverse, err := ReverseMultiFileDiff(files); err == nil {
			if _, err := PrintMultiFileDiff(reverse); err != nil {
				t.Fatal(err)
			}
		}
	})
}
