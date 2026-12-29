package diff

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ParseMultiFileDiff parses a multi-file unified diff. It returns an error if
// parsing failed as a whole, but does its best to parse as many files in the
// case of per-file errors. If it cannot detect when the diff of the next file
// begins, the hunks are added to the FileDiff of the previous file.
func ParseMultiFileDiff(diff []byte) ([]*FileDiff, error) {
	return ParseMultiFileDiffOptions(diff, ParseOptions{})
}

// ParseMultiFileDiffOptions parses a multi-file unified diff with the given options.
func ParseMultiFileDiffOptions(diff []byte, opts ParseOptions) ([]*FileDiff, error) {
	return NewMultiFileDiffReaderOptions(bytes.NewReader(diff), opts).ReadAllFiles()
}

// NewMultiFileDiffReader returns a new MultiFileDiffReader that reads
// a multi-file unified diff from r.
func NewMultiFileDiffReader(r io.Reader) *MultiFileDiffReader {
	return NewMultiFileDiffReaderOptions(r, ParseOptions{})
}

// NewMultiFileDiffReaderOptions returns a new MultiFileDiffReader that reads
// a multi-file unified diff from r with the given options.
func NewMultiFileDiffReaderOptions(r io.Reader, opts ParseOptions) *MultiFileDiffReader {
	return &MultiFileDiffReader{reader: newLineReaderOptions(r, opts)}
}

// MultiFileDiffReader reads a multi-file unified diff.
type MultiFileDiffReader struct {
	reader *lineReader
}

// ReadFile reads the next file unified diff (including headers and
// all hunks) from r. If there are no more files in the diff, it
// returns error io.EOF.
func (r *MultiFileDiffReader) ReadFile() (*FileDiff, error) {
	fd, _, err := r.ReadFileWithTrailingContent()
	return fd, err
}

// ReadFileWithTrailingContent reads the next file unified diff (including
// headers and all hunks) from r, also returning any trailing content. If there
// are no more files in the diff, it returns error io.EOF.
func (r *MultiFileDiffReader) ReadFileWithTrailingContent() (*FileDiff, string, error) {
	fr := &FileDiffReader{reader: r.reader}

	fd, err := fr.ReadAllHeaders()
	if err != nil {
		switch e := err.(type) {
		case *ParseError:
			if e.Err == ErrNoFileHeader || e.Err == ErrExtendedHeadersEOF {
				// Any non-diff content preceding a valid diff is included in the
				// extended headers of the following diff. In this way, mixed diff /
				// non-diff content can be parsed. Trailing non-diff content is
				// different: it doesn't make sense to return a FileDiff with only
				// extended headers populated. Instead, we return any trailing content
				// in case the caller needs it.
				trailing := ""
				if fd != nil {
					trailing = strings.Join(fd.Extended, "\n")
				}
				return nil, trailing, io.EOF
			}
			return nil, "", err

		case OverflowError:
			return fd, "", nil

		default:
			return nil, "", err
		}
	}

	// FileDiff is added/deleted file
	// No further collection of hunks needed
	if fd.NewName == "" {
		return fd, "", nil
	}

	// The next line may already belong to another file.
	hasHunks, err := r.reader.hasPrefix(0, string(hunkPrefix))
	if err != nil || !hasHunks {
		return fd, "", err
	}
	fd.Hunks, err = fr.HunksReader().ReadAllHunks()
	if pe, ok := err.(*ParseError); ok {
		if _, boundary := pe.Err.(*ErrBadHunkLine); boundary {
			return fd, "", nil
		}
	}
	if err != nil {
		return nil, "", err
	}

	return fd, "", nil
}

// ReadAllFiles reads all file unified diffs (including headers and all
// hunks) remaining in r.
func (r *MultiFileDiffReader) ReadAllFiles() ([]*FileDiff, error) {
	var ds []*FileDiff
	for {
		d, err := r.ReadFile()
		if d != nil {
			ds = append(ds, d)
		}
		if err == io.EOF {
			return ds, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// ParseFileDiff parses a file unified diff.
func ParseFileDiff(diff []byte) (*FileDiff, error) {
	return ParseFileDiffOptions(diff, ParseOptions{})
}

// ParseFileDiffOptions parses a file unified diff with the given options.
func ParseFileDiffOptions(diff []byte, opts ParseOptions) (*FileDiff, error) {
	return NewFileDiffReaderOptions(bytes.NewReader(diff), opts).Read()
}

// NewFileDiffReader returns a new FileDiffReader that reads a file
// unified diff.
func NewFileDiffReader(r io.Reader) *FileDiffReader {
	return NewFileDiffReaderOptions(r, ParseOptions{})
}

// NewFileDiffReaderOptions returns a new FileDiffReader that reads a file
// unified diff with the given options.
func NewFileDiffReaderOptions(r io.Reader, opts ParseOptions) *FileDiffReader {
	return &FileDiffReader{reader: newLineReaderOptions(r, opts)}
}

// FileDiffReader reads a unified file diff.
type FileDiffReader struct {
	reader *lineReader
}

// Read reads a file unified diff, including headers and hunks, from r.
func (r *FileDiffReader) Read() (*FileDiff, error) {
	fd, err := r.ReadAllHeaders()
	if err != nil {
		return nil, err
	}

	fd.Hunks, err = r.HunksReader().ReadAllHunks()
	if err != nil {
		return nil, err
	}

	return fd, nil
}

// ReadAllHeaders reads the file headers and extended headers (if any)
// from a file unified diff. It does not read hunks, and the returned
// FileDiff's Hunks field is nil. To read the hunks, call the
// (*FileDiffReader).HunksReader() method to get a HunksReader and
// read hunks from that.
func (r *FileDiffReader) ReadAllHeaders() (*FileDiff, error) {
	var err error
	fd := &FileDiff{}

	fd.Extended, err = r.ReadExtendedHeaders()
	if pe, ok := err.(*ParseError); ok && pe.Err == ErrExtendedHeadersEOF {
		wasEmpty := handleEmpty(fd)
		if wasEmpty {
			return fd, nil
		}
		return fd, err
	} else if _, ok := err.(OverflowError); ok {
		handleEmpty(fd)
		return fd, err
	} else if err != nil {
		return fd, err
	}

	var origTime, newTime *time.Time
	fd.OrigName, fd.NewName, origTime, newTime, err = r.ReadFileHeaders()
	if err != nil {
		return nil, err
	}
	if origTime != nil {
		fd.OrigTime = origTime
	}
	if newTime != nil {
		fd.NewTime = newTime
	}

	return fd, nil
}

// HunksReader returns a new HunksReader that reads hunks from r. The
// HunksReader's line and offset (used in error messages) is set to
// start where the file diff header ended (which means errors have the
// correct position information).
func (r *FileDiffReader) HunksReader() *HunksReader {
	return &HunksReader{reader: r.reader}
}

// ReadFileHeaders reads the unified file diff header (the lines that
// start with "---" and "+++" with the orig/new file names and
// timestamps). Or which starts with "Only in " with dir path and filename.
// "Only in" message is supported in POSIX locale: https://pubs.opengroup.org/onlinepubs/9699919799/utilities/diff.html#tag_20_34_10
func (r *FileDiffReader) ReadFileHeaders() (origName, newName string, origTimestamp, newTimestamp *time.Time, err error) {
	line, err := r.reader.peek(0)
	if err != nil && err != io.EOF {
		return "", "", nil, nil, err
	}
	if only, source, filename := parseOnlyInMessage(line); only {
		r.reader.consume()
		return filepath.Join(string(source), string(filename)), "", nil, nil, nil
	}
	origName, origTimestamp, err = r.readOneFileHeader([]byte("--- "))
	if err != nil {
		return "", "", nil, nil, err
	}

	newName, newTimestamp, err = r.readOneFileHeader([]byte("+++ "))
	if err != nil {
		return "", "", nil, nil, err
	}

	return unquoteFileName(origName), unquoteFileName(newName), origTimestamp, newTimestamp, nil
}

// unquoteFileName decodes a name quoted as a C string literal. Other names are
// returned as they are.
func unquoteFileName(name string) string {
	if strings.HasPrefix(name, `"`) {
		if unquoted, rest, err := readQuotedFilename(name); err == nil && rest == "" {
			return unquoted
		}
	}
	return name
}

// readOneFileHeader reads one of the file headers (prefix should be
// either "+++ " or "--- ").
func (r *FileDiffReader) readOneFileHeader(prefix []byte) (filename string, timestamp *time.Time, err error) {
	line, err := r.reader.readLine()
	if err == io.EOF {
		return "", nil, r.reader.parseError(ErrNoFileHeader)
	} else if err != nil {
		return "", nil, err
	}

	if !bytes.HasPrefix(line, prefix) {
		return "", nil, r.reader.parseError(ErrBadFileHeader)
	}

	line = line[len(prefix):]

	// A tab ends the name, so spaces before it, such as the trailing space in
	// git's "a/name \t", are part of the name. Names that contain spaces may
	// be terminated by a tab with no timestamp after it.
	filename, tsText, hasTab := strings.Cut(string(line), "\t")
	if hasTab {
		tsText = strings.TrimSpace(tsText)
	} else {
		// Git can emit Unicode whitespace literally with core.quotePath=false.
		filename = strings.Trim(filename, " \r")
	}
	if tsText != "" {
		var ts time.Time
		// Timestamp is optional, but this header has it.
		ts, err = time.Parse(diffTimeParseLayout, tsText)
		if err != nil {
			var err1 error
			ts, err1 = time.Parse(diffTimeParseWithoutTZLayout, tsText)
			if err1 != nil {
				return "", nil, err
			}
			err = nil
		}
		timestamp = &ts
	}

	return filename, timestamp, err
}

// OverflowError is returned when we have overflowed into the start
// of the next file while reading extended headers.
type OverflowError string

func (e OverflowError) Error() string {
	return fmt.Sprintf("overflowed into next file: %s", string(e))
}

// ReadExtendedHeaders reads the extended header lines, if any, from a
// unified diff file (e.g., git's "diff --git a/foo.go b/foo.go", "new
// mode <mode>", "rename from <path>", etc.).
func (r *FileDiffReader) ReadExtendedHeaders() ([]string, error) {
	var xheaders []string
	sawGitDiff := false
	inGitHeaders := false
	for {
		line, err := r.reader.peek(0)
		if err == io.EOF {
			return xheaders, r.reader.parseError(ErrExtendedHeadersEOF)
		} else if err != nil {
			return xheaders, err
		}

		isGitDiff := bytes.HasPrefix(line, []byte(gitExtendedHeaderDiff))
		if sawGitDiff && (isGitDiff || bytes.HasPrefix(line, []byte("commit "))) {
			return xheaders, OverflowError(line)
		}
		// The first line that can't belong to the git headers, such as the next
		// commit's message, ends a file without hunks.
		endsGitHeaders := false
		if inGitHeaders && !bytes.HasPrefix(line, []byte("--- ")) {
			kind := gitExtendedHeaderKind(string(line))
			endsGitHeaders = kind == "" && !isBlankHeader(string(line))
			// The body of a binary patch has no headers to recognize.
			inGitHeaders = !endsGitHeaders && kind != gitExtendedHeaderBinaryPatch
		}
		// Leave that line, or the format-patch footer, for the next read, but
		// don't turn an incomplete header block into a file just because it ends.
		if sawGitDiff && (endsGitHeaders || isSignature(line)) && handleEmpty(&FileDiff{Extended: xheaders}) {
			return xheaders, OverflowError(line)
		}
		sawGitDiff = sawGitDiff || isGitDiff
		inGitHeaders = inGitHeaders || isGitDiff
		if only, _, _ := parseOnlyInMessage(line); only || bytes.HasPrefix(line, []byte("--- ")) {
			return xheaders, nil
		}

		r.reader.consume()
		xheaders = append(xheaders, string(line))
	}
}

// readQuotedFilename extracts a quoted filename from the beginning of a string,
// returning the unquoted filename and any remaining text after the filename.
func readQuotedFilename(text string) (value string, remainder string, err error) {
	if text == "" || text[0] != '"' {
		return "", "", fmt.Errorf(`string must start with a '"': %s`, text)
	}

	// Git paths are byte strings. Decode only escapes: strconv.Unquote would
	// replace literal invalid UTF-8 emitted with core.quotePath=false.
	var name strings.Builder
	for text = text[1:]; len(text) > 0; {
		switch text[0] {
		case '"':
			return name.String(), text[1:], nil
		case '\n':
			return "", "", strconv.ErrSyntax
		case '\\':
			c, multibyte, rest, err := strconv.UnquoteChar(text, '"')
			if err != nil {
				return "", "", err
			}
			if multibyte {
				name.WriteRune(c)
			} else {
				name.WriteByte(byte(c))
			}
			text = rest
		default:
			name.WriteByte(text[0])
			text = text[1:]
		}
	}
	return "", "", strconv.ErrSyntax
}

// handleEmpty detects when FileDiff was an empty diff and will not have any hunks
// that follow. It updates fd fields from the parsed extended headers.
func handleEmpty(fd *FileDiff) (wasEmpty bool) {
	headers, ok := parseGitExtendedHeaders(fd.Extended)
	if !ok {
		return false
	}

	// Consume Git's header groups in order. Leave separators in Extended so
	// printing preserves the blank lines between commits.
	rest := headers[1:]
	for len(rest) > 0 && isBlankHeader(rest[len(rest)-1].raw) {
		rest = rest[:len(rest)-1]
	}
	isNewFile := rest.hasKind(0, gitExtendedHeaderNewFileMode)
	isDeletedFile := rest.hasKind(0, gitExtendedHeaderDeletedFileMode)
	metadataOnly := false
	if isNewFile || isDeletedFile {
		rest = rest[1:]
	} else if rest.hasPairAt(0, gitModeHeaderPair) {
		metadataOnly = true
		rest = rest[2:]
	}

	if rest.hasKind(0, gitExtendedHeaderSimilarity) {
		if !rest.hasPairAt(1, gitRenameHeaderPair) && !rest.hasPairAt(1, gitCopyHeaderPair) {
			return false
		}
		metadataOnly = true
		rest = rest[3:]
	} else if rest.hasKind(0, gitExtendedHeaderDissimilarity) {
		metadataOnly = false
		rest = rest[1:]
	}

	if rest.hasKind(0, gitExtendedHeaderIndex) {
		// Only an empty addition or deletion can end at the index line.
		metadataOnly = isNewFile || isDeletedFile
		rest = rest[1:]
	}
	if len(rest) == 0 {
		if !metadataOnly {
			return false
		}
	} else if !rest.hasBinaryChange() {
		return false
	}

	first, second, valid := splitDiffGitArgs(headers[0].value(), headers, "", "")
	if !valid {
		return false
	}
	fd.OrigName, fd.NewName = first.name, second.name
	if isNewFile {
		fd.OrigName = "/dev/null"
	}

	if isDeletedFile {
		fd.NewName = "/dev/null"
	}
	return true
}

var (
	// ErrNoFileHeader is when a file unified diff has no file header
	// (i.e., the lines that begin with "---" and "+++").
	ErrNoFileHeader = errors.New("expected file header, got EOF")

	// ErrBadFileHeader is when a file unified diff has a malformed
	// file header (i.e., the lines that begin with "---" and "+++").
	ErrBadFileHeader = errors.New("bad file header")

	// ErrExtendedHeadersEOF is when an EOF was encountered while reading extended file headers, which means that there were no ---/+++ headers encountered before hunks (if any) began.
	ErrExtendedHeadersEOF = errors.New("expected file header while reading extended headers, got EOF")

	// ErrBadOnlyInMessage is when a file have a malformed `only in` message
	// Should be in format `Only in {source}: {filename}`
	ErrBadOnlyInMessage = errors.New("bad 'only in' message")
)

// ParseHunks parses hunks from a unified diff. The diff must consist
// only of hunks and not include a file header; if it has a file
// header, use ParseFileDiff.
func ParseHunks(diff []byte) ([]*Hunk, error) {
	return ParseHunksOptions(diff, ParseOptions{})
}

// ParseHunksOptions parses hunks from a unified diff with the given options.
func ParseHunksOptions(diff []byte, opts ParseOptions) ([]*Hunk, error) {
	r := NewHunksReaderOptions(bytes.NewReader(diff), opts)
	hunks, err := r.ReadAllHunks()
	if err != nil {
		return nil, err
	}
	return hunks, nil
}

// NewHunksReader returns a new HunksReader that reads unified diff hunks
// from r.
func NewHunksReader(r io.Reader) *HunksReader {
	return NewHunksReaderOptions(r, ParseOptions{})
}

// NewHunksReaderOptions returns a new HunksReader that reads unified diff hunks
// from r with the given options.
func NewHunksReaderOptions(r io.Reader, opts ParseOptions) *HunksReader {
	return &HunksReader{reader: newLineReaderOptions(r, opts)}
}

// A HunksReader reads hunks from a unified diff.
type HunksReader struct {
	hunk   *Hunk
	reader *lineReader
}

func isSignature(line []byte) bool {
	return bytes.Equal(bytes.TrimSuffix(line, []byte("\r")), []byte("-- "))
}

// A signature or ---/+++/@@ sequence can be hunk data until both ranges end.
func (r *HunksReader) atFileBoundary(line []byte, complete bool) (bool, error) {
	if len(line) > 0 && !linePrefix(line[0]) {
		return true, nil
	}
	if !complete {
		return false, nil
	}
	if !bytes.HasPrefix(line, []byte("---")) {
		return isSignature(line), nil
	}
	if ok, err := r.reader.hasPrefix(1, "+++"); !ok || err != nil {
		return false, err
	}
	return r.reader.hasPrefix(2, string(hunkPrefix))
}

// ReadHunk reads one hunk from r. If there are no more hunks, it
// returns error io.EOF.
func (r *HunksReader) ReadHunk() (*Hunk, error) {
	r.hunk = nil
	var lastPrefix byte
	var origLinesRead, newLinesRead int32
	var blankLines int // read after both ranges were complete
	for {
		line, err := r.reader.peek(0)
		if err == io.EOF && r.hunk != nil {
			return r.hunk, nil
		}
		if err != nil {
			return nil, err
		}

		if r.hunk == nil {
			r.reader.consume()
			// Check for presence of hunk header.
			if !bytes.HasPrefix(line, hunkPrefix) {
				return nil, r.reader.parseError(ErrNoHunkHeader)
			}

			// Parse hunk header.
			r.hunk = &Hunk{}
			items := []interface{}{
				&r.hunk.OrigStartLine, &r.hunk.OrigLines,
				&r.hunk.NewStartLine, &r.hunk.NewLines,
			}
			header, section, err := normalizeHeader(string(line))
			if err != nil {
				return nil, r.reader.parseError(err)
			}
			n, err := fmt.Sscanf(header, hunkHeader, items...)
			if err != nil {
				return nil, r.reader.parseError(err)
			}
			if n < len(items) {
				return nil, r.reader.parseError(&ErrBadHunkHeader{header: string(line)})
			}

			r.hunk.Section = section
		} else {
			if bytes.HasPrefix(line, hunkPrefix) {
				return r.hunk, nil
			}
			complete := origLinesRead >= r.hunk.OrigLines && newLinesRead >= r.hunk.NewLines
			boundary, err := r.atFileBoundary(line, complete)
			if err != nil {
				return r.hunk, err
			}
			if boundary {
				return r.hunk, &ParseError{r.reader.line + 1, r.reader.offset, &ErrBadHunkLine{Line: line}}
			}
			r.reader.consume()
			if bytes.Equal(bytes.TrimSuffix(line, []byte("\r")), []byte(noNewlineMessage)) {
				switch lastPrefix {
				case '-':
					// Keep the separator between the old and new lines.
					r.hunk.OrigNoNewlineAt = int32(len(r.hunk.Body))
				case '+', ' ':
					r.hunk.Body = r.hunk.Body[:len(r.hunk.Body)-1]
				default:
					return nil, r.reader.parseError(errors.New("misplaced no-newline marker"))
				}
				lastPrefix = 0
				continue
			}

			lastPrefix = 0
			if len(line) > 0 {
				lastPrefix = line[0]
			}
			// A blank line after both ranges are complete can be the separator
			// between commits in git log -p. Keep it only if more of the hunk follows.
			if complete && len(line) == 0 {
				blankLines++
				continue
			}
			for ; blankLines > 0; blankLines-- {
				r.hunk.Body = append(r.hunk.Body, '\n')
			}

			// An empty line may be context whose leading space was stripped.
			switch lastPrefix {
			case 0, ' ':
				origLinesRead++
				newLinesRead++
			case '-':
				origLinesRead++
			case '+':
				newLinesRead++
			}

			r.hunk.Body = append(r.hunk.Body, line...)
			r.hunk.Body = append(r.hunk.Body, '\n')
		}
	}
}

const noNewlineMessage = `\ No newline at end of file`

// linePrefixes is the set of all characters a valid line in a diff
// hunk can start with. '\' can appear in diffs when no newline is
// present at the end of a file.
// See: 'http://www.gnu.org/software/diffutils/manual/diffutils.html#Incomplete-Lines'
var linePrefixes = []byte{' ', '-', '+', '\\'}

// linePrefix returns true if 'c' is in 'linePrefixes'.
func linePrefix(c byte) bool {
	for _, p := range linePrefixes {
		if p == c {
			return true
		}
	}
	return false
}

// normalizeHeader takes a header of the form:
// "@@ -linestart[,chunksize] +linestart[,chunksize] @@ section"
// and returns two strings, with the first in the form:
// "@@ -linestart,chunksize +linestart,chunksize @@".
// where linestart and chunksize are both integers. The second is the
// optional section header. chunksize may be omitted from the header
// if its value is 1. normalizeHeader returns an error if the header
// is not in the correct format.
func normalizeHeader(header string) (string, string, error) {
	header = strings.TrimSuffix(header, "\r")
	// Split the header into five parts: the first '@@', the two
	// ranges, the last '@@', and the optional section.
	pieces := strings.SplitN(header, " ", 5)
	if len(pieces) < 4 {
		return "", "", &ErrBadHunkHeader{header: header}
	}

	if pieces[0] != "@@" {
		return "", "", &ErrBadHunkHeader{header: header}
	}
	for i := 1; i < 3; i++ {
		if !strings.ContainsRune(pieces[i], ',') {
			pieces[i] = pieces[i] + ",1"
		}
	}
	if pieces[3] != "@@" {
		return "", "", &ErrBadHunkHeader{header: header}
	}

	var section string
	if len(pieces) == 5 {
		section = pieces[4]
	}
	return strings.Join(pieces, " "), strings.TrimSpace(section), nil
}

// ReadAllHunks reads all remaining hunks from r. A successful call
// returns err == nil, not err == EOF. Because ReadAllHunks is defined
// to read until EOF, it does not treat end of file as an error to be
// reported.
func (r *HunksReader) ReadAllHunks() ([]*Hunk, error) {
	var hunks []*Hunk
	start := r.reader.line
	for {
		// Separators and no-newline markers count even when omitted from Body.
		position := r.reader.line - start + 1
		hunk, err := r.ReadHunk()
		if err == io.EOF {
			return hunks, nil
		}
		if hunk != nil {
			hunk.StartPosition = int32(position)
			hunks = append(hunks, hunk)
		}
		if err != nil {
			return hunks, err
		}
	}
}

// parseOnlyInMessage checks if line is a "Only in {source}: {filename}" and returns source and filename
func parseOnlyInMessage(line []byte) (bool, []byte, []byte) {
	if !bytes.HasPrefix(line, onlyInMessagePrefix) {
		return false, nil, nil
	}
	line = line[len(onlyInMessagePrefix):]
	idx := bytes.Index(line, []byte(": "))
	if idx < 0 {
		return false, nil, nil
	}
	filename := bytes.TrimSuffix(line[idx+2:], []byte("\r"))
	return true, line[:idx], filename
}

// A ParseError is a description of a unified diff syntax error.
type ParseError struct {
	Line   int   // Line where the error occurred
	Offset int64 // Offset where the error occurred
	Err    error // The actual error
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("line %d, char %d: %s", e.Line, e.Offset, e.Err)
}

// ErrNoHunkHeader indicates that a unified diff hunk header was
// expected but not found during parsing.
var ErrNoHunkHeader = errors.New("no hunk header")

// ErrBadHunkHeader indicates that a malformed unified diff hunk
// header was encountered during parsing.
type ErrBadHunkHeader struct {
	header string
}

func (e *ErrBadHunkHeader) Error() string {
	if e.header == "" {
		return "bad hunk header"
	}
	return "bad hunk header: " + e.header
}

// ErrBadHunkLine is when a line not beginning with ' ', '-', '+', or
// '\' is encountered while reading a hunk. In the context of reading
// a single hunk or file, it is an unexpected error. In a multi-file
// diff, however, it indicates that the current file's diff is
// complete (and remaining diff data will describe another file
// unified diff).
type ErrBadHunkLine struct {
	Line []byte
}

func (e *ErrBadHunkLine) Error() string {
	m := "bad hunk line (does not start with ' ', '-', '+', or '\\')"
	if len(e.Line) == 0 {
		return m
	}
	return m + ": " + string(e.Line)
}
