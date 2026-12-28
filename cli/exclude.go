package cli

import (
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// buildPathspecArgs builds the trailing "-- <pathspec>..." git arguments:
// includes limit the command to those paths, and directory excludes (those
// ending in "/", or "\" on Windows) become literal exclude pathspecs, with
// forward slashes like the paths git stores. Glob excludes are left to
// matchesExcludePattern, since git's glob semantics differ from ours. With
// excludes but no includes, the whole repo stands in so git has something to
// subtract from. Returns nil when there's nothing to restrict.
//
// Git reads pathspecs relative to the directory it runs in (-C <--path>), but
// for the log commands --path names the repository, and exclude patterns match
// paths from its root, so the default include and the excludes are anchored
// with :(top). Plain "." would silently narrow the output to --path's
// subdirectory, which only cloc wants. Includes keep git's meaning.
func buildPathspecArgs(includes, excludes []string) []string {
	var dirExcludes []string
	for _, pattern := range excludes {
		pattern = filepath.ToSlash(pattern)
		if strings.HasSuffix(pattern, "/") {
			dirExcludes = append(dirExcludes, ":(top,exclude,literal)"+pattern)
		}
	}
	if len(includes) == 0 && len(dirExcludes) == 0 {
		return nil
	}
	if len(includes) == 0 {
		includes = []string{":(top)"}
	}
	return slices.Concat([]string{"--"}, includes, dirExcludes)
}

// pathMatchesAnyExclude reports whether path matches any of the --exclude
// patterns in excludes (see matchesExcludePattern). path must be
// slash-separated and relative to the repository root, as git prints it;
// otherwise directory patterns can silently miss it.
func pathMatchesAnyExclude(path string, excludes []string) bool {
	for _, pattern := range excludes {
		if matchesExcludePattern(path, pattern) {
			return true
		}
	}
	return false
}

// matchesExcludePattern reports whether name, a slash-separated path from the
// repository root, matches an --exclude pattern: a prefix if the pattern ends
// in "/", otherwise a glob tried against the whole name and its last element.
// It uses path rather than filepath because on Windows filepath.Match doesn't
// treat "/" as a separator, so "gen/*.go" would also match "gen/sub/a.go".
// On Windows a backslash in pattern counts as "/", so it can't escape a glob
// character there. A malformed glob matches nothing.
func matchesExcludePattern(name, pattern string) bool {
	pattern = filepath.ToSlash(pattern)
	if strings.HasSuffix(pattern, "/") {
		return strings.HasPrefix(name, pattern)
	}
	if matched, _ := path.Match(pattern, name); matched {
		return true
	}
	matched, _ := path.Match(pattern, path.Base(name))
	return matched
}
