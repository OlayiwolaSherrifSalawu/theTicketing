package web

import (
	"net/url"
	"testing"

	friends "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/domain"
)

func TestGoingText(t *testing.T) {
	people := []friends.Person{{UserName: "ada"}, {UserName: "bola"}, {UserName: "chidi"}, {UserName: "dayo"}}
	for n, want := range []string{"", "ada is going", "ada and bola are going", "ada, bola and 1 more are going", "ada, bola and 2 more are going"} {
		if got := goingText(people[:n]); got != want {
			t.Errorf("%d people: %q, want %q", n, got, want)
		}
	}
}

func TestWhatsAppURL(t *testing.T) {
	const text = "Come to Rock & Roll + 50% #1 with me: https://x.example/event/1?invite=a_b-c"
	u, err := url.Parse(whatsAppURL(text))
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("text"); u.Host != "wa.me" || got != text {
		t.Errorf("opens %s with %q", u.Host, got)
	}
}
