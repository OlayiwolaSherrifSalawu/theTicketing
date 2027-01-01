package domain

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MinPassword is the fewest characters a password may have. app.js and
	// the forms repeat it, so people hear about it while typing.
	MinPassword      = 10
	maxPasswordBytes = 72 // bcrypt ignores everything past 72 bytes

	// A word or run anyone would try first counts as this many characters.
	guessableWorth = 2
	// What a password must still be worth once those are discounted.
	minWorth = 8
)

// guessable are the words that turn up most in leaked passwords, and ones
// people would pick on this site.
var guessable = []string{
	"password", "passwort", "passcode", "pass", "welcome", "letmein", "login", "admin", "administrator", "user",
	"guest", "test", "default", "changeme", "secret", "master", "qwerty", "azerty", "iloveyou", "love", "lovely",
	"sunshine", "princess", "dragon", "monkey", "football", "baseball", "soccer", "superman", "batman", "pokemon",
	"shadow", "michael", "jordan", "ashley", "daniel", "charlie", "jessica", "liverpool", "chelsea", "arsenal",
	"barcelona", "manchester", "computer", "internet", "google", "facebook", "whatsapp", "instagram", "flower",
	"summer", "winter", "spring", "autumn", "monday", "friday", "january", "december", "hello", "freedom", "trustno",
	"blessing", "blessed", "blessme", "jesus", "christ", "jesuschrist", "godisgood", "god", "amen", "grace", "favour", "money",
	"nigeria", "naija", "lagos", "abuja", "ghana", "kenya", "africa", "theticketing", "ticketing", "tickets", "ticket", "event",
}

// keyRows are what a run can follow: the alphabet, the digits and the
// keyboard, forwards or backwards.
var keyRows = []string{"abcdefghijklmnopqrstuvwxyz", "01234567890", "qwertyuiop", "asdfghjkl", "zxcvbnm", "1qaz2wsx3edc4rfv5tgb", "1q2w3e4r5t6y"}

// lookalikes undoes the swaps people make to dress a word up, like p@ssw0rd.
var lookalikes = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "5", "s", "7", "t", "@", "a", "$", "s", "!", "i")

// CheckPassword returns an *InvalidError for a password nobody may choose:
// one that is too short, or that is mostly a common word, a run of keys, or
// something about the account, such as its username and email address.
func CheckPassword(password string, about ...string) error {
	if utf8.RuneCountInString(password) < MinPassword {
		return &InvalidError{"password", "Use at least 10 characters."}
	}
	if len(password) > maxPasswordBytes {
		return &InvalidError{"password", "Password must be at most 72 bytes long."}
	}
	if worth(password, about) < minWorth {
		return &InvalidError{"password", "That password is too easy to guess. Try three or four unrelated words."}
	}
	return nil
}

// worth is how many characters of the password someone would have to guess.
func worth(password string, about []string) int {
	words := slices.Clone(guessable)
	for _, s := range about {
		s, _, _ = strings.Cut(strings.ToLower(s), "@") // an address's provider is no secret, but no clue either
		for _, w := range append(strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), s) {
			if utf8.RuneCountInString(w) >= 3 {
				words = append(words, w)
			}
		}
	}
	// Longest first, so "password" isn't taken for "pass" and "word".
	slices.SortFunc(words, func(a, b string) int { return len(b) - len(a) })

	left := strings.ToLower(password)
	total := 0
	for _, w := range words {
		// Same length in and out, as every swap is one byte for one byte.
		for _, form := range []string{w, lookalikes.Replace(w)} {
			for {
				i := strings.Index(left, form)
				if i < 0 {
					i = strings.Index(lookalikes.Replace(left), form)
				}
				if i < 0 {
					break
				}
				left = left[:i] + " " + left[i+len(form):]
				total += guessableWorth
			}
		}
	}
	for _, part := range strings.Fields(left) {
		total += unpredictable([]rune(part))
	}
	return total
}

// unpredictable counts characters, with a run of three or more, like "1234",
// "asdf" or "aaaa", and a repeat of the whole so far, counted once.
func unpredictable(s []rune) int {
	for n := 1; n <= len(s)/2; n++ { // "abXabXabX" is only worth "abX"
		if len(s)%n == 0 && strings.Repeat(string(s[:n]), len(s)/n) == string(s) {
			s = s[:n]
			break
		}
	}
	n := 0
	for i := 0; i < len(s); {
		run := runLength(s[i:])
		if run >= 3 {
			n += guessableWorth
		} else {
			run = 1
			n++
		}
		i += run
	}
	return n
}

func runLength(s []rune) int {
	best := 1
	for best < len(s) && s[best] == s[0] {
		best++
	}
	for _, row := range keyRows {
		back := []rune(row)
		slices.Reverse(back)
		for _, line := range []string{row, string(back)} {
			n := best
			for n < len(s) && strings.Contains(line, string(s[:n+1])) {
				n++
			}
			best = max(best, n)
		}
	}
	return best
}
