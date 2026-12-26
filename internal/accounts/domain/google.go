package domain

import (
	"strings"
	"unicode"
)

// GoogleUser is who Google says is signing in. Google has verified the email
// address. ID identifies them: an address can change hands, so it doesn't.
type GoogleUser struct {
	ID           string
	EmailAddress string
	Name         string
}

// SuggestedUserName is a username made from their name, or "" when it has too
// few letters. It never comes from the email address, which is private.
func (g GoogleUser) SuggestedUserName() string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, g.Name)
	if checkUserName(name) != nil {
		return ""
	}
	return name
}
