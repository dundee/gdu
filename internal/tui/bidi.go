package tui

import (
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-text/typesetting/bidi"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
	xbidi "golang.org/x/text/unicode/bidi"
)

// displayName prepares a file name for a tview cell: in display order,
// unless the terminal reorders right-to-left text itself, and escaped.
// Direction controls are dropped either way, so that a name cannot pass for
// another one.
func (ui *UI) displayName(name string) string {
	if ui.noBidi {
		return tview.Escape(dropBidiControls(name))
	}
	return tview.Escape(visualOrder(name))
}

// displayPath is displayName for a path. Each segment is ordered on its own,
// so that a path keeps reading from the root on the left even when its
// directories have right-to-left names.
func (ui *UI) displayPath(path string) string {
	if ui.noBidi || !mayHaveRightToLeft(path) {
		return tview.Escape(dropBidiControls(path))
	}
	var b strings.Builder
	b.Grow(len(path))
	start := 0
	for i, r := range path {
		if isPathSeparator(r) {
			b.WriteString(visualOrder(path[start:i]))
			b.WriteRune(r)
			start = i + utf8.RuneLen(r)
		}
	}
	b.WriteString(visualOrder(path[start:]))
	return tview.Escape(b.String())
}

func isPathSeparator(r rune) bool {
	return r == '/' || (r == '\\' && runtime.GOOS == "windows")
}

// terminalReordersBidi reports whether gdu runs in a terminal that applies
// the Unicode Bidirectional Algorithm itself, where text in display order
// would be reversed a second time: VTE 0.58 and later (GNOME Terminal and
// others), Konsole and mlterm.
func terminalReordersBidi(getenv func(string) string) bool {
	if vte, err := strconv.Atoi(getenv("VTE_VERSION")); err == nil && vte >= 5800 {
		return true
	}
	return getenv("KONSOLE_VERSION") != "" || getenv("MLTERM") != ""
}

// visualOrder returns s with its characters in the order they appear on
// screen, for terminals that draw cells left to right in the order they are
// written. It follows the Unicode Bidirectional Algorithm for a
// left-to-right paragraph, like the rest of a gdu row: right-to-left runs are
// reversed, numbers in them keep their digit order, mirrored characters such
// as brackets are swapped, and combining marks stay after their letter. Each
// line is ordered on its own. Explicit direction controls are dropped, not
// obeyed, so that a name cannot pass for another one.
func visualOrder(s string) string {
	if !mayHaveRightToLeft(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	start := 0
	for i, r := range s {
		if isParagraphSeparator(r) {
			b.WriteString(visualOrderLine(s[start:i]))
			b.WriteRune(r)
			start = i + utf8.RuneLen(r)
		}
	}
	b.WriteString(visualOrderLine(s[start:]))
	return b.String()
}

func visualOrderLine(line string) string {
	line = dropBidiControls(line)
	if !mayHaveRightToLeft(line) {
		return line
	}

	runes := []rune(line)
	levels := resolveLevels(runes)

	// Reorder whole graphemes so that a combining mark keeps following its
	// letter; every character of a grapheme has the same level.
	type cluster struct {
		text  string
		level bidi.Level
	}
	clusters := make([]cluster, 0, len(runes))
	var maxLevel bidi.Level
	pos := 0
	gr := uniseg.NewGraphemes(line)
	for gr.Next() {
		c := cluster{text: gr.Str(), level: levels[pos]}
		pos += len(gr.Runes())
		if c.level%2 == 1 {
			c.text = mirror(c.text)
		}
		maxLevel = max(maxLevel, c.level)
		clusters = append(clusters, c)
	}

	// Rule L2: from the highest level down to the lowest odd one, reverse
	// every run of characters at that level or above.
	for lvl := maxLevel; lvl >= 1; lvl-- {
		for i := 0; i < len(clusters); {
			if clusters[i].level < lvl {
				i++
				continue
			}
			j := i
			for j < len(clusters) && clusters[j].level >= lvl {
				j++
			}
			for a, b := i, j-1; a < b; a, b = a+1, b-1 {
				clusters[a], clusters[b] = clusters[b], clusters[a]
			}
			i = j
		}
	}

	var b strings.Builder
	b.Grow(len(line))
	for _, c := range clusters {
		b.WriteString(c.text)
	}
	return b.String()
}

// resolveLevels gives the embedding level of each character of one line of a
// left-to-right paragraph without explicit direction controls: 0 for
// left-to-right, 1 for right-to-left, 2 for a number inside right-to-left
// text. go-text resolves which characters are right to left, but reports
// one level per run of either direction, so a number (level 2) followed by
// Latin text (level 0) would share a level; the numbers are found here with
// rules W1, W2, W4, W5 and W7.
func resolveLevels(runes []rune) []bidi.Level {
	levels := directionLevels(runes)
	classes := numberClasses(runes)

	// W2 and W7: a European number after left-to-right text, or at the start,
	// counts as left to right; after right-to-left text it stays a number.
	lastStrong := xbidi.L
	for i, c := range classes {
		if c == xbidi.L || c == xbidi.R || c == xbidi.AL {
			lastStrong = c
			continue
		}
		if levels[i] == 0 && (c == xbidi.AN || (c == xbidi.EN && lastStrong != xbidi.L)) {
			levels[i] = 2
		}
	}
	return levels
}

// directionLevels gives 1 to each right-to-left character and 0 to the rest.
func directionLevels(runes []rune) []bidi.Level {
	var p bidi.Paragraph
	runs := p.Segment(runes, bidi.LeftToRight)

	levels := make([]bidi.Level, len(runes))
	for i := range runs.NumRuns() {
		run := runs.Run(i)
		if !run.IsLeftToRight() {
			for j := run.Start; j < run.End; j++ {
				levels[j] = 1
			}
		}
	}
	return levels
}

// numberClasses gives the bidi class of each character, with marks given
// the class before them (W1) and the separators and terminators that belong
// to a number given its class (W4, W5).
func numberClasses(runes []rune) []xbidi.Class {
	classes := make([]xbidi.Class, len(runes))
	for i, r := range runes {
		prop, _ := xbidi.LookupRune(r)
		classes[i] = prop.Class()
		if classes[i] == xbidi.NSM {
			classes[i] = xbidi.ON
			if i > 0 {
				classes[i] = classes[i-1]
			}
		}
	}
	is := func(i int, c xbidi.Class) bool { return i >= 0 && i < len(classes) && classes[i] == c }

	// W4: one separator between two numbers of the same kind joins them.
	for i, c := range classes {
		switch {
		case (c == xbidi.ES || c == xbidi.CS) && is(i-1, xbidi.EN) && is(i+1, xbidi.EN):
			classes[i] = xbidi.EN
		case c == xbidi.CS && is(i-1, xbidi.AN) && is(i+1, xbidi.AN):
			classes[i] = xbidi.AN
		}
	}

	// W5: terminators such as % and currency signs next to a number join it.
	for i := 0; i < len(classes); i++ {
		if classes[i] != xbidi.ET {
			continue
		}
		j := i
		for j < len(classes) && classes[j] == xbidi.ET {
			j++
		}
		if is(i-1, xbidi.EN) || is(j, xbidi.EN) {
			for k := i; k < j; k++ {
				classes[k] = xbidi.EN
			}
		}
		i = j
	}
	return classes
}

// mayHaveRightToLeft reports whether s has a right-to-left letter, an Arabic
// number or a direction control, so that other text skips the algorithm.
func mayHaveRightToLeft(s string) bool {
	for _, r := range s {
		switch {
		case r < 0x0590:
		case r <= 0x08ff, // Hebrew, Arabic, Syriac, Thaana, NKo, ...
			r >= 0xfb1d && r <= 0xfdff, r >= 0xfe70 && r <= 0xfeff, // presentation forms
			r >= 0x10800 && r <= 0x10fff, r >= 0x1e800 && r <= 0x1efff, // historic scripts
			isBidiControl(r):
			return true
		}
	}
	return false
}

func isParagraphSeparator(r rune) bool {
	prop, _ := xbidi.LookupRune(r)
	return prop.Class() == xbidi.B
}

// dropBidiControls removes the direction controls from s.
func dropBidiControls(s string) string {
	return strings.Map(func(r rune) rune {
		if isBidiControl(r) {
			return -1
		}
		return r
	}, s)
}

// isBidiControl reports whether r is an invisible direction mark or
// embedding, override or isolate control.
func isBidiControl(r rune) bool {
	switch r {
	case '\u061c', '\u200e', '\u200f',
		'\u202a', '\u202b', '\u202c', '\u202d', '\u202e',
		'\u2066', '\u2067', '\u2068', '\u2069':
		return true
	}
	return false
}

// mirrored are the mirrored characters other than paired brackets, which
// golang.org/x/text mirrors, that are likely in file names.
var mirrored = map[rune]rune{
	'<': '>', '>': '<',
	'\u00ab': '\u00bb', '\u00bb': '\u00ab', // guillemets
	'\u2039': '\u203a', '\u203a': '\u2039', // single guillemets
	'\u2264': '\u2265', '\u2265': '\u2264', // less and greater or equal
}

// mirror swaps a character for its mirror image, as rule L4 asks for in
// right-to-left text.
func mirror(g string) string {
	r, size := utf8.DecodeRuneInString(g)
	if size != len(g) {
		return g
	}
	if m, ok := mirrored[r]; ok {
		return string(m)
	}
	if prop, _ := xbidi.LookupRune(r); prop.IsBracket() {
		return xbidi.ReverseString(g)
	}
	return g
}
