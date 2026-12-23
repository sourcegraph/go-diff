package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/sourcegraph/go-diff/diff"
)

// A diagnostic program to aid in debugging diff parsing or printing
// errors.

const stdin = "<stdin>"

var (
	diffPath = flag.String("f", stdin, "filename of diff (default: stdin)")
	fileIdx  = flag.Int("i", -1, "if >= 0, only print and report errors from the i'th file (0-indexed)")
)

func main() {
	log.SetFlags(0)
	flag.Parse()

	var diffFile *os.File
	if *diffPath == stdin {
		diffFile = os.Stdin
	} else {
		var err error
		diffFile, err = os.Open(*diffPath)
		if err != nil {
			log.Fatal(err)
		}
	}
	defer diffFile.Close()

	r := diff.NewMultiFileDiffReaderOptions(diffFile, diff.ParseOptions{KeepCR: true})
	for i := 0; ; i++ {
		fdiff, err := r.ReadFile()
		if err == io.EOF {
			break
		}
		if *fileIdx >= 0 && i != *fileIdx {
			continue
		}
		if err != nil {
			log.Fatalf("err read file(%d): %s", i, err)
		}
		label := fmt.Sprintf("orig(%s) new(%s)", fdiff.OrigName, fdiff.NewName)
		log.Printf("ok read: %s", label)
		if err := diff.WriteFileDiff(os.Stdout, fdiff); err != nil {
			log.Fatalf("err print %s: %s", label, err)
		}
		if *fileIdx >= 0 {
			break
		}
	}
}
