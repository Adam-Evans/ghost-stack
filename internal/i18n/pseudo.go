package i18n

import (
	"regexp"
	"strings"
)

// verb matches a fmt verb, so pseudo-locales leave placeholders working.
var verb = regexp.MustCompile(`%(\[\d+\])?[-+# 0]*\d*(\.\d+)?[a-zA-Z%]`)

var accents = strings.NewReplacer(
	"a", "á", "b", "ƀ", "c", "ç", "d", "ḓ", "e", "é", "f", "ƒ", "g", "ĝ", "h", "ĥ", "i", "î", "j", "ĵ",
	"k", "ķ", "l", "ļ", "m", "ɱ", "n", "ñ", "o", "ö", "p", "þ", "q", "ǫ", "r", "ŕ", "s", "š", "t", "ţ",
	"u", "û", "v", "ṽ", "w", "ŵ", "x", "ẋ", "y", "ý", "z", "ž",
	"A", "Á", "B", "Ɓ", "C", "Ç", "D", "Ḓ", "E", "É", "F", "Ƒ", "G", "Ĝ", "H", "Ĥ", "I", "Î", "J", "Ĵ",
	"K", "Ķ", "L", "Ļ", "M", "Ṁ", "N", "Ñ", "O", "Ö", "P", "Þ", "Q", "Ǫ", "R", "Ŕ", "S", "Š", "T", "Ţ",
	"U", "Û", "V", "Ṽ", "W", "Ŵ", "X", "Ẋ", "Y", "Ý", "Z", "Ž",
)

var padding = []string{"öñé", "ţŵö", "ţĥŕéé", "ƒöûŕ", "ƒîṽé", "šîẋ"}

// Pseudo marks brackets every en-XA message, so a test can tell translated
// text from text that skipped the catalogue.
const PseudoOpen, PseudoClose = "⟦", "⟧"

// accented turns English into en-XA: accented letters, about 40% longer with
// filler words, inside ⟦ ⟧.
func accented(msg string) string {
	if strings.TrimSpace(msg) == "" {
		return msg
	}
	var b strings.Builder
	b.WriteString(PseudoOpen)
	letters := 0
	eachText(msg, func(text string, isVerb bool) {
		if isVerb {
			b.WriteString(text)
			return
		}
		letters += len(text)
		b.WriteString(accents.Replace(text))
	})
	for i, added := 0, 0; added*10 < letters*4; i++ {
		w := padding[i%len(padding)]
		b.WriteString(" " + w)
		added += len([]rune(w)) + 1
	}
	b.WriteString(PseudoClose)
	return b.String()
}

// rightToLeft turns English into ar-XB: each run of text is wrapped in a
// right-to-left override, so the layout and the text both read as RTL would.
func rightToLeft(msg string) string {
	var b strings.Builder
	eachText(msg, func(text string, isVerb bool) {
		if isVerb || strings.TrimSpace(text) == "" {
			b.WriteString(text)
			return
		}
		b.WriteString("‮" + text + "‬")
	})
	return b.String()
}

func eachText(msg string, f func(text string, isVerb bool)) {
	last := 0
	for _, m := range verb.FindAllStringIndex(msg, -1) {
		if m[0] > last {
			f(msg[last:m[0]], false)
		}
		f(msg[m[0]:m[1]], true)
		last = m[1]
	}
	if last < len(msg) {
		f(msg[last:], false)
	}
}
