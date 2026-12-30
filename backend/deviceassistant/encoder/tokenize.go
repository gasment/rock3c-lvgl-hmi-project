package encoder

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Use the model's case-sensitive BERT Chinese pre-tokenizer. Delimit Han
// characters, ASCII symbols and punctuation; split other words greedily.
// Never truncate a control request, in particular a trailing negation.
func (e *Encoder) tokenize(text string) (ids [length]uint16, n int, err error) {
	ids[0] = 101
	n = 1
	known := false
	emit := func(id uint16) bool {
		if n >= length-1 {
			return false
		}
		if id != 100 {
			known = true
		}
		ids[n] = id
		n++
		return true
	}
	split := func(r rune) bool {
		return unicode.Is(unicode.Han, r) || unicode.IsPunct(r) || (r <= 127 && unicode.IsSymbol(r))
	}
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		if unicode.IsSpace(r) {
			text = text[size:]
			continue
		}
		if split(r) {
			id, ok := e.tokens[text[:size]]
			if !ok {
				id = 100
			}
			if !emit(id) {
				return ids, n, ErrTooLong
			}
			text = text[size:]
			continue
		}
		end := strings.IndexFunc(text, func(c rune) bool { return unicode.IsSpace(c) || split(c) })
		if end < 0 {
			end = len(text)
		}
		word := text[:end]
		text = text[end:]
		if utf8.RuneCountInString(word) > 100 {
			return ids, n, ErrTooLong
		}
		start, wasKnown := n, known
		for word != "" {
			prefix := ""
			if n != start {
				prefix = "##"
			}
			size := len(word)
			for size > 0 {
				if id, ok := e.tokens[prefix+word[:size]]; ok {
					if !emit(id) {
						return ids, n, ErrTooLong
					}
					word = word[size:]
					break
				}
				_, tail := utf8.DecodeLastRuneInString(word[:size])
				size -= tail
			}
			if size == 0 {
				clear(ids[start:n])
				n, known = start, wasKnown
				if !emit(100) {
					return ids, n, ErrTooLong
				}
				break
			}
		}
	}
	if !known {
		return ids, n, ErrNoTokens
	}
	ids[n] = 102
	return ids, n + 1, nil
}
