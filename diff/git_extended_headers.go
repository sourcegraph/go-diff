package diff

import "strings"

const (
	gitExtendedHeaderDiff            = "diff --git "
	gitExtendedHeaderOldMode         = "old mode "
	gitExtendedHeaderNewMode         = "new mode "
	gitExtendedHeaderNewFileMode     = "new file mode "
	gitExtendedHeaderDeletedFileMode = "deleted file mode "
	gitExtendedHeaderRenameFrom      = "rename from "
	gitExtendedHeaderRenameTo        = "rename to "
	gitExtendedHeaderCopyFrom        = "copy from "
	gitExtendedHeaderCopyTo          = "copy to "
	gitExtendedHeaderSimilarity      = "similarity index "
	gitExtendedHeaderDissimilarity   = "dissimilarity index "
	gitExtendedHeaderIndex           = "index "
	gitExtendedHeaderBinaryFiles     = "Binary files "
	gitExtendedHeaderBinaryPatch     = "GIT binary patch"
)

var knownGitExtendedHeaderKinds = [...]string{
	gitExtendedHeaderDiff,
	gitExtendedHeaderOldMode,
	gitExtendedHeaderNewMode,
	gitExtendedHeaderNewFileMode,
	gitExtendedHeaderDeletedFileMode,
	gitExtendedHeaderRenameFrom,
	gitExtendedHeaderRenameTo,
	gitExtendedHeaderCopyFrom,
	gitExtendedHeaderCopyTo,
	gitExtendedHeaderSimilarity,
	gitExtendedHeaderDissimilarity,
	gitExtendedHeaderIndex,
	gitExtendedHeaderBinaryFiles,
	gitExtendedHeaderBinaryPatch,
}

type gitExtendedHeader struct {
	raw  string
	kind string
}

func (h gitExtendedHeader) value() string {
	return h.raw[len(h.kind):]
}

type gitExtendedHeaders []gitExtendedHeader

func parseGitExtendedHeaders(raw []string) (gitExtendedHeaders, bool) {
	// A git log preamble belongs to Extended but isn't part of the patch.
	for len(raw) > 0 && !strings.HasPrefix(raw[0], gitExtendedHeaderDiff) {
		raw = raw[1:]
	}
	if len(raw) == 0 {
		return nil, false
	}

	headers := make(gitExtendedHeaders, len(raw))
	for i, line := range raw {
		headers[i].raw = line
		headers[i].kind = gitExtendedHeaderKind(line)
	}
	return headers, true
}

func gitExtendedHeaderKind(line string) string {
	for _, kind := range knownGitExtendedHeaderKinds {
		if strings.HasPrefix(line, kind) {
			return kind
		}
	}
	return ""
}

type gitExtendedHeaderPair struct {
	from string
	to   string
}

var (
	gitModeHeaderPair   = gitExtendedHeaderPair{gitExtendedHeaderOldMode, gitExtendedHeaderNewMode}
	gitRenameHeaderPair = gitExtendedHeaderPair{gitExtendedHeaderRenameFrom, gitExtendedHeaderRenameTo}
	gitCopyHeaderPair   = gitExtendedHeaderPair{gitExtendedHeaderCopyFrom, gitExtendedHeaderCopyTo}
)

func (h gitExtendedHeaders) hasKind(index int, kind string) bool {
	return index >= 0 && index < len(h) && h[index].kind == kind
}

func (h gitExtendedHeaders) hasPairAt(index int, pair gitExtendedHeaderPair) bool {
	return h.hasKind(index, pair.from) && h.hasKind(index+1, pair.to)
}

func (h gitExtendedHeaders) pathChange() (from, to string) {
	for i := range h {
		if h.hasPairAt(i, gitRenameHeaderPair) || h.hasPairAt(i, gitCopyHeaderPair) {
			return unquoteFileName(strings.TrimSuffix(h[i].value(), "\r")),
				unquoteFileName(strings.TrimSuffix(h[i+1].value(), "\r"))
		}
	}
	return "", ""
}

func (h gitExtendedHeaders) hasBinaryChange() bool {
	return len(h) == 1 && h.hasKind(0, gitExtendedHeaderBinaryFiles) ||
		len(h) > 1 && h.hasKind(0, gitExtendedHeaderBinaryPatch)
}

func (h gitExtendedHeaders) pairIndices(pair gitExtendedHeaderPair) (from, to int, ok bool) {
	from, to = -1, -1
	for i, header := range h {
		if from < 0 && header.kind == pair.from {
			from = i
		}
		if to < 0 && header.kind == pair.to {
			to = i
		}
	}
	return from, to, from >= 0 && to >= 0
}
