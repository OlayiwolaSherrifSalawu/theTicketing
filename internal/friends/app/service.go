// Package app holds what people can do with friends: add them, see where
// they are going, and invite them to events.
package app

import (
	"context"
	"strings"

	friends "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/domain"
)

// Service is used through its own methods for what has rules, and through
// the store it embeds for the rest.
type Service struct{ friends.Store }

// Add asks the person with that username to be friends. It returns them, and
// whether they already are because that person had asked first.
func (s *Service) Add(ctx context.Context, userID, userName string) (friends.Person, bool, error) {
	person, err := s.ByUserName(ctx, strings.TrimPrefix(strings.TrimSpace(userName), "@"))
	if err != nil {
		return friends.Person{}, false, err
	}
	if person.ID == userID {
		return person, false, friends.ErrSelf
	}
	circle, err := s.Circle(ctx, userID)
	if err != nil {
		return person, false, err
	}
	// Answering someone who asked first isn't another request.
	asking := false
	for _, p := range circle.Asking {
		asking = asking || p.ID == person.ID
	}
	if !asking && len(circle.Asked) >= friends.MaxWaiting {
		return person, false, friends.ErrTooManyWaiting
	}
	now, err := s.Ask(ctx, userID, person.ID)
	return person, now, err
}
