package app

import (
	"context"
	"errors"
	"testing"
	"time"

	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
)

// pages counts how often other sites are asked for a page.
type pages struct{ asked int }

func (p *pages) Read(context.Context, string) (discovery.PageDetails, error) {
	p.asked++
	return discovery.PageDetails{Title: "Quiz"}, nil
}

func TestLookUpLimits(t *testing.T) {
	const link = "https://example.com/quiz"
	p := &pages{}
	s := &Service{Pages: p}
	ctx := context.Background()

	// Sites that refuse automated visitors are never asked, and don't use
	// up the member's lookups.
	for _, closed := range []string{"https://www.instagram.com/p/1", "https://x.com/a", "https://m.facebook.com/events/1"} {
		if _, err := s.LookUp(ctx, "ada", closed); !errors.Is(err, discovery.ErrNoAutomation) {
			t.Errorf("%s: err = %v", closed, err)
		}
	}
	if p.asked != 0 {
		t.Fatalf("closed sites were asked %d times", p.asked)
	}
	for range maxLookups {
		if d, err := s.LookUp(ctx, "ada", link); err != nil || d.Title != "Quiz" {
			t.Fatalf("LookUp = %+v, %v", d, err)
		}
	}
	if _, err := s.LookUp(ctx, "ada", link); !errors.Is(err, discovery.ErrTooManyLookups) {
		t.Errorf("err = %v, want the limit", err)
	}
	if _, err := s.LookUp(ctx, "bola", link); err != nil {
		t.Errorf("one member's limit affected another: %v", err)
	}
	if p.asked != maxLookups+1 {
		t.Errorf("site was asked %d times", p.asked)
	}
	if !s.lookups.allow("ada", time.Now().Add(lookupWindow+time.Minute)) {
		t.Error("the limit should wear off")
	}
}
