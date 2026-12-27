// Package common contains commong logic and interfaces used across Gdu
// nolint: revive //Why: this is common package
package common

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode"
)

// gitignorePatterns are the patterns of a .gitignore-style file. Those naming
// a directory wherever it lies are tails matched against the last elements
// of a path (see ignore.Pattern); the others are regex fragments matched
// against the whole path.
type gitignorePatterns struct {
	tails     [][]string
	fragments []string
}

// readGitignoreFile returns the patterns of the .gitignore-style file
// ignoreFile. Patterns with a leading / are matched relative to scanRoots.
// Blank lines and # comments are skipped. Negated (!) and match-everything
// patterns are rejected with an error rather than skipped, because both
// would silently make gdu report less than is really on disk.
func readGitignoreFile(ignoreFile string, scanRoots []string) (patterns gitignorePatterns, err error) {
	file, err := os.Open(ignoreFile)
	if err != nil {
		return patterns, err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		pattern := trimGitignoreLine(scanner.Text())
		if pattern == "" || strings.HasPrefix(pattern, "#") {
			continue
		}
		if strings.HasPrefix(pattern, "!") {
			return patterns, fmt.Errorf(
				"negated pattern %q on line %d of %s is not supported: gdu prunes whole "+
					"directories, so an already ignored directory cannot be un-ignored; "+
					"remove the line or drop the pattern it negates",
				pattern, lineNo, ignoreFile)
		}
		fragment, err := TranslateGitignorePattern(pattern, scanRoots)
		if err != nil {
			return patterns, fmt.Errorf("invalid pattern %q on line %d of %s: %w",
				pattern, lineNo, ignoreFile, err)
		}
		if tail, ok := gitignoreTail(pattern); ok {
			patterns.tails = append(patterns.tails, tail)
			continue
		}
		patterns.fragments = append(patterns.fragments, fragment)
	}

	return patterns, scanner.Err()
}

// trimGitignoreLine removes the leading and trailing whitespace of a line of
// a .gitignore-style file, except that, as in git, a trailing space escaped
// with a backslash (foo\ ) is kept as part of the pattern.
func trimGitignoreLine(line string) string {
	line = strings.TrimLeftFunc(line, unicode.IsSpace)
	end := 0
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line):
			i++ // the escaped char is part of the pattern, even a space
		case strings.IndexByte(" \t\r\v\f", line[i]) >= 0:
			continue
		}
		end = i + 1
	}
	return line[:end]
}

// gitignoreClass is a character class gitignoreTail takes: no escapes, no
// nested brackets, no ] first.
var gitignoreClass = regexp.MustCompile(`\[[!^]?[^\[\]\\]+\]`)

// gitignoreTail returns the path.Match patterns of the last elements of a
// path the gitignore pattern matches, when it matches a directory wherever
// it lies: a pattern which is not anchored, such as node_modules, *.log or
// build/Release. ok is false for any other pattern, such as an anchored one
// or one holding **, which is matched by the regular expression
// TranslateGitignorePattern makes of it; that does the same for these,
// except that a class never matches a separator, as in git.
func gitignoreTail(pattern string) (tail []string, ok bool) {
	body, rooted := stripGitignoreDecorations(pattern)
	if rooted || body == "" || strings.Contains(body, `\`) || strings.Contains(body, "**") {
		return nil, false
	}
	for element := range strings.SplitSeq(body, "/") {
		if strings.ContainsAny(gitignoreClass.ReplaceAllString(element, ""), "[]") {
			return nil, false
		}
		element = strings.ReplaceAll(element, "[!", "[^")
		if _, err := path.Match(element, ""); err != nil {
			return nil, false
		}
		tail = append(tail, element)
	}
	return tail, true
}

// TranslateGitignorePattern converts one .gitignore-style pattern into a
// regular expression fragment matched against the whole directory path.
//
// A trailing / (directory marker) is accepted, a name without / matches at any
// depth, and / in the pattern matches either path separator so that patterns
// written for Unix also match Windows paths. A leading / anchors the pattern to
// scanRoots; with no scanRoots it anchors to the start of the path instead.
func TranslateGitignorePattern(pattern string, scanRoots []string) (string, error) {
	body, rooted := stripGitignoreDecorations(pattern)
	if body == "" {
		return "", errors.New("pattern has no name to match")
	}

	var expr strings.Builder
	switch {
	case !rooted:
		expr.WriteString(`(?:.*[\\/])?`)
	case len(scanRoots) > 0:
		expr.WriteString(scanRootPrefix(scanRoots))
	}
	for i := 0; i < len(body); {
		i = writeGitignorePatternPart(&expr, body, i)
	}

	regex := expr.String()
	compiled, err := regexp.Compile(`^(?:` + regex + `)$`)
	if err != nil {
		return "", err
	}
	if matchesEveryPath(compiled, rooted, scanRoots) {
		return "", errors.New(
			"pattern matches every directory, which would hide the whole scan")
	}
	return regex, nil
}

// stripGitignoreDecorations removes the parts of a pattern that carry meaning
// on their own - the directory marker, the root anchor and the ** segments
// that gdu's whole-directory pruning makes redundant - and reports whether
// what is left is anchored to the scanned root.
func stripGitignoreDecorations(pattern string) (body string, rooted bool) {
	// directory marker; gdu ignores only dirs anyway
	body = strings.TrimSuffix(pattern, "/")
	// anchor to the scanned root
	body, rooted = strings.CutPrefix(body, "/")
	body = strings.TrimPrefix(body, "./")
	// leading **/ means "at any depth", which is what the non-rooted
	// prefix already provides
	if rest, ok := strings.CutPrefix(body, "**/"); ok {
		body = rest
		rooted = false
	}
	// gdu skips whole directories, so a/** means "the dir a itself"
	body = strings.TrimSuffix(body, "/**")
	return body, rooted
}

// scanRootPrefix builds the alternation of scanned roots that a pattern
// anchored with a leading / is matched against, followed by a separator.
// gdu resolves every scanned path with filepath.Abs, so anchoring at the start
// of the regex alone would never match anything.
func scanRootPrefix(scanRoots []string) string {
	quoted := make([]string, 0, len(scanRoots))
	for _, root := range scanRoots {
		// a root of "/" (or "C:\") must not contribute its own separator,
		// the one appended below would double it
		trimmed := strings.TrimRight(root, `/\`)
		quoted = append(quoted, regexp.QuoteMeta(trimmed))
	}
	return `(?:` + strings.Join(quoted, "|") + `)[\\/]`
}

// matchesEveryPath reports whether a translated pattern is so broad that it
// would prune the entire scan. Patterns such as "*", "**" or "/**" are legal
// gitignore but meaningless to gdu, and silently returning an empty tree is
// far worse than refusing the pattern. The sentinels use NUL bytes so that no
// realistic pattern can match them by intent; a rooted pattern is probed
// under the scanned root it is anchored to.
func matchesEveryPath(compiled *regexp.Regexp, rooted bool, scanRoots []string) bool {
	prefix := ""
	if rooted && len(scanRoots) > 0 {
		prefix = strings.TrimRight(scanRoots[0], `/\`) + "/"
	}
	return compiled.MatchString(prefix+"\x00\x01") || compiled.MatchString(prefix+"\x00\x01/\x02\x03")
}

// writeGitignorePatternPart translates the pattern element starting at
// position i (a literal char, glob wildcard, escape or character class) into
// its regular expression form and returns the position of the next element.
func writeGitignorePatternPart(expr *strings.Builder, pattern string, i int) int {
	switch c := pattern[i]; c {
	case '/':
		if i+3 < len(pattern) && pattern[i+1] == '*' && pattern[i+2] == '*' && pattern[i+3] == '/' {
			// /**/ matches zero or more directories
			expr.WriteString(`(?:[\\/].*)?[\\/]`)
			return i + 4
		}
		expr.WriteString(`[\\/]`)
	case '*':
		if i+1 < len(pattern) && pattern[i+1] == '*' {
			expr.WriteString(`.*`)
			return i + 2
		}
		expr.WriteString(`[^\\/]*`)
	case '?':
		expr.WriteString(`[^\\/]`)
	case '\\':
		// gitignore escape, e.g. \# or \ ; the next char is literal
		if i+1 < len(pattern) {
			expr.WriteString(regexp.QuoteMeta(string(pattern[i+1])))
			return i + 2
		}
		expr.WriteString(`\\`)
	case '[':
		return writeGitignoreClass(expr, pattern, i)
	default:
		if strings.ContainsRune(`.+()|^${}]`, rune(c)) {
			expr.WriteByte('\\')
		}
		expr.WriteByte(c)
	}
	return i + 1
}

// writeGitignoreClass translates a [...] character class, which may hold
// POSIX classes such as [:alpha:], starting at the opening bracket at
// position i and returns the position right after the class; without a
// closing bracket the '[' is a literal.
func writeGitignoreClass(expr *strings.Builder, pattern string, i int) int {
	j := i + 1
	if j < len(pattern) && (pattern[j] == '!' || pattern[j] == '^') {
		j++
	}
	if j < len(pattern) && pattern[j] == ']' {
		j++
	}
	for j < len(pattern) && pattern[j] != ']' {
		// a POSIX class such as [:digit:] holds a ] of its own; the regexp
		// syntax supports it as it is
		if strings.HasPrefix(pattern[j:], "[:") {
			if end := strings.Index(pattern[j+2:], ":]"); end >= 0 {
				j += end + 4
				continue
			}
		}
		j++
	}
	if j >= len(pattern) {
		expr.WriteString(`\[`)
		return i + 1
	}
	content := pattern[i+1 : j]
	if rest, ok := strings.CutPrefix(content, "!"); ok {
		content = "^" + rest
	}
	expr.WriteString("[" + content + "]")
	return j + 1
}
