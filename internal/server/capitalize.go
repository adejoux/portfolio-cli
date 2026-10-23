package server

import (
	"unicode"
	"unicode/utf8"
)

// capitalize upper-cases the first letter of a single word such as an item
// kind or a command name. It replaces the deprecated strings.Title.
func capitalize(word string) string {
	r, size := utf8.DecodeRuneInString(word)
	if r == utf8.RuneError {
		return word
	}
	return string(unicode.ToUpper(r)) + word[size:]
}
