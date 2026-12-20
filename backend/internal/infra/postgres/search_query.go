package postgres

import (
	"strings"
	"unicode"
)

// prefixTSQuery turns typeahead input into a to_tsquery expression: every word
// must match and the last one matches as a prefix ("cordless dril" →
// "cordless & dril:*"). Words are runs of Unicode letters, marks and digits, so
// tsquery operators, quotes and other punctuation in user input never reach the
// parser. Returns "" when the input has no words (an empty to_tsquery
// matches nothing). ponytail: prefixes are not stemmed against the english stemmer, so
// "drilli" misses "drilling" (stored as 'drill') until the word is complete;
// a pg_trgm index is the upgrade if that matters.
func prefixTSQuery(search string) string {
	words := strings.FieldsFunc(search, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r)
	})
	if len(words) == 0 {
		return ""
	}
	words[len(words)-1] += ":*"
	return strings.Join(words, " & ")
}
