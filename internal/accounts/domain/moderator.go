package domain

// Moderator is the one account that reviews reported links, named by its
// email address. The zero value means the site has no moderator.
type Moderator struct{ email string }

func NewModerator(email string) Moderator { return Moderator{normalEmail(email)} }

// Is reports whether u is the moderator. A nil user is a guest.
func (m Moderator) Is(u *User) bool {
	return u != nil && m.email != "" && u.EmailAddress == m.email
}
