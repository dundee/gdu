package rtl

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const shalom = "\u05e9\u05dc\u05d5\u05dd" // Hebrew "peace"

func TestOnlyRightToLeftTextNeedsReordering(t *testing.T) {
	assert.False(t, mayHaveRightToLeft("\u65e5\u672c\u8a9e \U0001f600 \u2014 \u00e9t\u00e9.txt"))
	assert.True(t, mayHaveRightToLeft("a"+shalom))
	assert.True(t, mayHaveRightToLeft("abc\u202e"))
}

func TestTerminalsThatReorderThemselvesAreDetected(t *testing.T) {
	env := func(kv ...string) func(string) string {
		return func(k string) string {
			for i := 0; i < len(kv); i += 2 {
				if kv[i] == k {
					return kv[i+1]
				}
			}
			return ""
		}
	}

	assert.True(t, TerminalReorders(env("VTE_VERSION", "7600")))
	assert.False(t, TerminalReorders(env("VTE_VERSION", "5202")), "VTE before 0.58 has no bidi")
	assert.True(t, TerminalReorders(env("KONSOLE_VERSION", "250401")))
	assert.True(t, TerminalReorders(env("MLTERM", "3.9.3")))
	assert.False(t, TerminalReorders(env("TERM", "xterm-256color")))
}

// Explicit direction controls are dropped rather than obeyed: a name such as
// "invoice<RLO>fdp.exe" must not pass for a PDF in a tool that deletes files.
func TestVisualOrderIgnoresDirectionalControls(t *testing.T) {
	// RIGHT-TO-LEFT OVERRIDE ... POP DIRECTIONAL FORMATTING
	assert.Equal(t, "x abc", VisualOrder("x \u202eabc\u202c"))
	assert.Equal(t, "invoicefdp.exe", VisualOrder("invoice\u202efdp.exe"))
}
