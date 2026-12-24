package discover

import (
	"context"
	"log"
)

// Service keeps each city's listings fresh and answers searches from the
// database, so a visitor never waits on another site.
type Service struct {
	Store   *Store
	Fetcher *Fetcher
	Log     *log.Logger
}

// Refresh starts a background fetch if the city's listings are missing or
// stale, and reports what is available meanwhile.
func (s *Service) Refresh(ctx context.Context, c *City) (Status, error) {
	won, err := s.Store.claim(ctx, c.Key)
	if err != nil {
		return Status{}, err
	}
	if won {
		go s.fetch(c)
	}
	return s.Store.status(ctx, c.Key)
}

func (s *Service) fetch(c *City) {
	defer func() {
		if p := recover(); p != nil {
			s.Log.Printf("discover %s: panic: %v", c.Key, p)
		}
	}()
	// Detached from the request: the visitor may leave before it's done.
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	events, err := s.Fetcher.City(ctx, c)
	if err != nil {
		s.Log.Printf("discover %s: %v", c.Key, err)
	}
	saveCtx, cancelSave := context.WithTimeout(context.Background(), runTimeout)
	defer cancelSave()
	if err := s.Store.save(saveCtx, c.Key, events, events != nil); err != nil {
		s.Log.Printf("discover %s: saving: %v", c.Key, err)
		return
	}
	s.Log.Printf("discover %s: %d events", c.Key, len(events))
}
