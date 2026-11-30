package services

import (
	"regexp"
	"strings"
)

var (
	phoneSeparators = regexp.MustCompile(`[\s\-.()]`)
	phonePattern    = regexp.MustCompile(`^08[1-9][0-9]{7,10}$`)
)

func NormalizePhone(raw string) (string, bool) {
	p := phoneSeparators.ReplaceAllString(strings.TrimSpace(raw), "")
	switch {
	case strings.HasPrefix(p, "+62"):
		p = "0" + p[3:]
	case strings.HasPrefix(p, "62"):
		p = "0" + p[2:]
	case strings.HasPrefix(p, "8"):
		p = "0" + p
	}
	return p, phonePattern.MatchString(p)
}
