package main

// Some models (Canto 4, acceptance beta 119) call the whole command as ONE quoted argument:
//
//	brain-mail "kalender termine --von 2031-03-11 --bis 2031-03-12"
//
// splitJoined turns such a single argument back into separate words, as a shell would, when it
// starts with a known command word (a leading »brain-mail« word is dropped). Anything else stays as
// it is. The release check (freigabe.go) and the test fence (sperre.go) then see the same command
// as with separate arguments; the release token comes from the environment and is not touched.

import "strings"

var commandWords = map[string]bool{
	"mail": true, "kalender": true, "pruefen": true, "zugriff": true, "anmelden": true,
	"abmelden": true, "version": true, "selbsttest": true, "hilfe": true, "help": true,
}

func splitJoined(list []string) []string {
	if len(list) != 1 || !strings.ContainsAny(list[0], " \t\r\n") {
		return list
	}
	words, ok := splitWords(list[0])
	if !ok {
		return list
	}
	if len(words) > 0 && (words[0] == "brain-mail" || strings.EqualFold(words[0], "brain-mail.exe")) {
		words = words[1:]
	}
	if len(words) == 0 || !commandWords[words[0]] {
		return list
	}
	return words
}

// splitWords splits at white space outside quotes. '…' is taken literally, "…" too except \" for a
// quote; a backslash elsewhere stays (Windows paths). ok is false for an unclosed quote.
func splitWords(s string) (words []string, ok bool) {
	var b strings.Builder
	inWord := false
	var quote rune
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case quote == '"':
			if r == '\\' && i+1 < len(runes) && runes[i+1] == '"' {
				b.WriteRune('"')
				i++
			} else if r == '"' {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t' || r == '\r' || r == '\n':
			if inWord {
				words = append(words, b.String())
				b.Reset()
				inWord = false
			}
		default:
			b.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, false
	}
	if inWord {
		words = append(words, b.String())
	}
	return words, true
}
