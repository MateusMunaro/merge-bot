package domain

import "strings"

type SHA string

const minComparableSHALength = 7

func (s SHA) Matches(other SHA) bool {
	a, b := strings.ToLower(string(s)), strings.ToLower(string(other))
	if len(a) < minComparableSHALength || len(b) < minComparableSHALength {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	return strings.HasPrefix(b, a)
}

func (s SHA) Short() string {
	const shortLength = 12
	if len(s) <= shortLength {
		return string(s)
	}
	return string(s[:shortLength])
}
