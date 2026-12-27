// Package upstream finds an upstream issue or PR that matches a failure
// signature, without a language model.
package upstream

import (
	"strings"
	"unicode"
)

// stopWords carry no signal when comparing error text with issue prose.
var stopWords = map[string]bool{
	"the": true, "a": true, "an": true, "and": true, "or": true, "to": true,
	"of": true, "in": true, "is": true, "for": true, "on": true, "with": true,
	"this": true, "that": true, "it": true, "at": true, "be": true, "as": true,
	"by": true, "from": true, "was": true, "are": true, "when": true,
}

// Normalize turns an error report into the bag of tokens used for matching:
// lower case, URLs, hex ids, numbers and punctuation dropped, stop words gone.
func Normalize(text string) []string {
	lower := strings.ToLower(text)
	lower = replaceURLs(lower)
	fields := strings.FieldsFunc(lower, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
	})
	seen := map[string]bool{}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if len(f) < 2 || stopWords[f] || isNoise(f) {
			continue
		}
		if seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

// replaceURLs removes URLs and path-like ids that differ for every failure.
func replaceURLs(s string) string {
	var b strings.Builder
	for _, tok := range strings.Split(s, " ") {
		if strings.Contains(tok, "://") || strings.HasPrefix(tok, "www.") {
			continue
		}
		b.WriteString(tok)
		b.WriteString(" ")
	}
	return b.String()
}

// isNoise drops tokens that look like ids, hashes or bare numbers.
func isNoise(tok string) bool {
	if len(tok) > 24 {
		return true
	}
	alnum := 0
	digits := 0
	for _, r := range tok {
		if unicode.IsDigit(r) {
			digits++
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			alnum++
		}
	}
	if alnum == 0 {
		return true
	}
	return digits*2 >= alnum && !strings.ContainsAny(tok, "abcdefghijklmnopqrstuvwxyz")
}

// trigrams returns the set of three-character shingles of a token set.
func trigrams(tokens []string) map[string]bool {
	out := map[string]bool{}
	for _, t := range tokens {
		if len(t) < 3 {
			out[t] = true
			continue
		}
		for i := 0; i+3 <= len(t); i++ {
			out[t[i:i+3]] = true
		}
	}
	return out
}

// Score is the similarity in [0,1] between an error text and a candidate: how
// much of the error's wording the candidate contains (coverage), plus a trigram
// overlap that tolerates wording drift. Coverage dominates because an issue
// body is far longer than an error line.
func Score(errorText, candidate string) float64 {
	a, b := Normalize(errorText), Normalize(candidate)
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	in := map[string]bool{}
	for _, t := range b {
		in[t] = true
	}
	found := 0
	for _, t := range a {
		if in[t] {
			found++
		}
	}
	coverage := float64(found) / float64(len(a))
	trigramScore := jaccardSets(trigrams(a), trigrams(b))
	return 0.7*coverage + 0.3*trigramScore
}

func jaccardSets(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	union := len(a) + len(b)
	for k := range a {
		if b[k] {
			inter++
			union--
		}
	}
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}
