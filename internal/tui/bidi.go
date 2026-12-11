package tui

import (
	"strings"

	"github.com/go-text/typesetting/bidi"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
	xbidi "golang.org/x/text/unicode/bidi"
)

// visualOrder returns s with its characters in the order they appear on
// screen, for terminals that draw cells left to right in the order they are
// written. Hebrew, Arabic and other right-to-left text is reversed as the
// Unicode Bidirectional Algorithm says, numbers inside it keep their digit
// order, brackets in it are mirrored, and combining marks stay after the
// letter they belong to. The text is laid out as a left-to-right paragraph,
// like the rest of a gdu row.
func visualOrder(s string) string {
	if !mayHaveRightToLeft(s) {
		return s
	}

	runes := []rune(s)
	var p bidi.Paragraph
	runs := p.Segment(runes, bidi.LeftToRight)

	// The level of each character: even is left to right, odd right to left.
	// go-text only reports levels per run of one direction, which is exact
	// unless a name nests explicit embedding controls.
	levels := make([]bidi.Level, len(runes))
	for i := range runs.NumRuns() {
		run := runs.Run(i)
		for j := run.Start; j < run.End; j++ {
			levels[j] = run.Level
		}
	}

	// Reorder whole graphemes so that a combining mark keeps following its
	// letter; every character of a grapheme has the same level.
	type cluster struct {
		text  string
		level bidi.Level
	}
	var clusters []cluster
	var maxLevel bidi.Level
	pos := 0
	gr := uniseg.NewGraphemes(s)
	for gr.Next() {
		c := cluster{text: gr.Str(), level: levels[pos]}
		pos += len(gr.Runes())
		if isBidiControl(c.text) {
			continue
		}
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
	b.Grow(len(s))
	for _, c := range clusters {
		b.WriteString(c.text)
	}
	return b.String()
}

// mayHaveRightToLeft reports whether s has a character from the first block
// of right-to-left scripts (Hebrew) or later, so that plain Latin, Cyrillic
// and Greek names skip the algorithm.
func mayHaveRightToLeft(s string) bool {
	for _, r := range s {
		if r >= 0x0590 {
			return true
		}
	}
	return false
}

// isBidiControl reports whether g is an invisible directional formatting
// character, which terminals would otherwise draw as a blank or a box.
func isBidiControl(g string) bool {
	switch g {
	case "\u061c", "\u200e", "\u200f",
		"\u202a", "\u202b", "\u202c", "\u202d", "\u202e",
		"\u2066", "\u2067", "\u2068", "\u2069":
		return true
	}
	return false
}

// mirror swaps a bracket for its counterpart, as rule L4 asks for brackets
// in right-to-left text.
func mirror(g string) string {
	r := []rune(g)
	if len(r) != 1 {
		return g
	}
	if prop, _ := xbidi.LookupRune(r[0]); prop.IsBracket() {
		return xbidi.ReverseString(g)
	}
	return g
}

// displayText prepares a name or path for a tview cell: in display order,
// unless the terminal reorders right-to-left text itself, and escaped.
// Each path segment is ordered on its own, so that a path keeps reading from
// the root on the left even when its directories have right-to-left names.
func (ui *UI) displayText(s string) string {
	if !ui.noBidi && mayHaveRightToLeft(s) {
		segments := strings.FieldsFunc(s, isPathSeparator)
		var b strings.Builder
		b.Grow(len(s))
		rest := s
		for _, seg := range segments {
			i := strings.Index(rest, seg)
			b.WriteString(rest[:i])
			b.WriteString(visualOrder(seg))
			rest = rest[i+len(seg):]
		}
		b.WriteString(rest)
		s = b.String()
	}
	return tview.Escape(s)
}

func isPathSeparator(r rune) bool {
	return r == '/' || r == '\\'
}
