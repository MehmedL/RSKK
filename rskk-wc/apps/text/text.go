package text

import (
	"strings"
	"unicode"
)

// разделя съдържанието на текстов файл на отделни думи с малко букви
func Words(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-'
	})
	words := fields[:0]
	for _, f := range fields {
		if f = strings.Trim(f, "-"); f != "" {
			words = append(words, strings.ToLower(f))
		}
	}
	return words
}
