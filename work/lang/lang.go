// Package lang says OpenBar's words in the language it shows. The code
// writes them in Chinese, as OpenBar first spoke; en has them in English,
// es in Spanish.
package lang

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
)

// A language has its words in the first of words with them.
type language struct {
	tag   string
	words []map[string]string
}

var languages = [...]language{{"zh", nil}, {"en", []map[string]string{en}}, {"es", []map[string]string{es, en}}}

var shown atomic.Int32 // of languages

// Set shows the language of tag, as mygo.App.Locale names it: Chinese for
// any of Chinese ("zh-Hans", "zh-Hant") and for none, Spanish for any of
// Spanish ("es-MX"), English for the rest.
func Set(tag string) {
	base, _, _ := strings.Cut(tag, "-")
	i := slices.IndexFunc(languages[:], func(l language) bool { return l.tag == base })
	switch {
	case tag == "":
		i = 0
	case i < 0:
		i = 1
	}
	shown.Store(int32(i))
}

// Shown is the language OpenBar shows: "zh", "en" or "es".
func Shown() string { return languages[shown.Load()].tag }

// Chinese is whether OpenBar shows Chinese: where it does not, dates, large
// numbers and names are written as in English.
func Chinese() bool { return shown.Load() == 0 }

// T is s, written in Chinese, in the language shown, or in English where it
// has no word for it: s itself where en has none either, as for a stock's
// own Chinese name. A word that says two things in English carries which
// after a bar, "坐标|画线": the bar and what follows it never show.
func T(s string) string {
	for _, words := range languages[shown.Load()].words {
		if w, ok := words[s]; ok {
			return w
		}
	}
	if i := strings.IndexByte(s, '|'); i >= 0 {
		return s[:i]
	}
	return s
}

// F is fmt.Sprintf of format, written in Chinese, in the language shown.
func F(format string, args ...any) string { return fmt.Sprintf(T(format), args...) }
