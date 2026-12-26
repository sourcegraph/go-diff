package diff

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

var ErrLineReaderUninitialized = errors.New("line reader not initialized")

func newLineReaderOptions(r io.Reader, opts ParseOptions) *lineReader {
	br := bufio.NewReader(r)
	lr := &lineReader{reader: br, keepCR: opts.KeepCR}
	// Editors and shells on Windows commonly prefix text files with a UTF-8
	// byte order mark. It is not part of the first line; left in place it
	// hides the first "--- " or "diff --git" header from the parser.
	if b, _ := br.Peek(len(utf8BOM)); bytes.Equal(b, utf8BOM) {
		br.Discard(len(utf8BOM))
		lr.offset = int64(len(utf8BOM))
	}
	return lr
}

var utf8BOM = []byte("\xef\xbb\xbf")

// All parser layers share the same cursor. At most three lines are needed to
// distinguish a ---/+++/@@ file boundary from changed lines inside a hunk.
type lineReader struct {
	reader *bufio.Reader
	keepCR bool
	line   int
	offset int64
	queued [3][]byte
	n      int
	err    error
}

// peek returns the zero-based lookahead line without advancing the position.
func (r *lineReader) peek(i int) ([]byte, error) {
	for r.n <= i {
		if r.err != nil {
			return nil, r.err
		}
		line, err := r.reader.ReadBytes('\n')
		r.err = err
		if err != nil && (err != io.EOF || len(line) == 0) {
			return nil, err
		}
		r.queued[r.n] = line
		r.n++
	}
	line := bytes.TrimSuffix(r.queued[i], []byte{'\n'})
	if !r.keepCR {
		line = bytes.TrimSuffix(line, []byte{'\r'})
	}
	return line, nil
}

func (r *lineReader) hasPrefix(i int, prefix string) (bool, error) {
	line, err := r.peek(i)
	if err == io.EOF {
		return false, nil
	}
	return bytes.HasPrefix(line, []byte(prefix)), err
}

// consume advances past a successfully peeked line, including its original ending.
func (r *lineReader) consume() {
	r.line++
	r.offset += int64(len(r.queued[0]))
	r.n--
	copy(r.queued[:r.n], r.queued[1:])
	r.queued[r.n] = nil
}

func (r *lineReader) readLine() ([]byte, error) {
	line, err := r.peek(0)
	if err == nil {
		r.consume()
	}
	return line, err
}

func (r *lineReader) parseError(err error) *ParseError {
	return &ParseError{r.line, r.offset, err}
}
