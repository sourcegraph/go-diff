package diff

import "strings"

type gitPath struct {
	raw  string // Original spelling, including any quotes and escapes.
	name string // Decoded filename.
}

// splitDiffGitArgs keeps the raw and decoded arguments together so reversing
// uses the same boundary as parsing. Valid but ambiguous lines return zero paths.
func splitDiffGitArgs(args string, headers gitExtendedHeaders, origName, newName string) (gitPath, gitPath, bool) {
	args = strings.TrimSuffix(args, "\r")
	var first gitPath
	var next string
	switch i := strings.IndexByte(args, '"'); {
	case i == 0:
		name, rest, err := readQuotedFilename(args)
		if err != nil || len(rest) < 2 || rest[0] != ' ' {
			return gitPath{}, gitPath{}, false
		}
		first = gitPath{args[:len(args)-len(rest)], name}
		next = rest[1:]
	case i > 0:
		if i < 2 || args[i-1] != ' ' {
			return gitPath{}, gitPath{}, false
		}
		first = gitPath{args[:i-1], args[:i-1]}
		next = args[i:]
	default:
		space := strings.IndexByte(args, ' ')
		if space <= 0 || space == len(args)-1 {
			return gitPath{}, gitPath{}, false
		}
		if strings.Contains(args[space+1:], " ") {
			space = gitPathSeparator(args, headers, origName, newName)
			if space < 0 {
				return gitPath{}, gitPath{}, true
			}
		}
		first = gitPath{args[:space], args[:space]}
		next = args[space+1:]
	}

	second := gitPath{next, next}
	if next[0] == '"' {
		name, rest, err := readQuotedFilename(next)
		if err != nil || rest != "" {
			return gitPath{}, gitPath{}, false
		}
		second.name = name
	}
	return first, second, true
}

// gitPathSeparator resolves unquoted paths containing spaces. Only trust
// rename/copy or file headers if they account for both arguments.
func gitPathSeparator(args string, headers gitExtendedHeaders, origName, newName string) int {
	from, to := headers.pathChange()
	if from != "" && to != "" {
		if args == from+" "+to {
			return len(from)
		}
		if _, paths, ok := strings.Cut(args, "/"); ok {
			if next, ok := strings.CutPrefix(paths, from+" "); ok && strings.HasSuffix(next, "/"+to) {
				return len(args) - len(next) - 1
			}
		}
	}
	if origName != "" && newName != "" && args == origName+" "+newName {
		return len(origName)
	}

	// A mode change or empty file may have no other path headers. Identical
	// paths have equal space counts even if their prefixes differ in length.
	spaces := strings.Count(args, " ")
	if spaces%2 == 0 {
		return -1
	}
	sep := -1
	for n := 0; n <= spaces/2; n++ {
		sep += 1 + strings.IndexByte(args[sep+1:], ' ')
	}
	first, second := args[:sep], args[sep+1:]
	_, orig, hasOrig := strings.Cut(first, "/")
	_, next, hasNext := strings.Cut(second, "/")
	if first == second || hasOrig && hasNext && orig == next {
		return sep
	}
	return -1
}
