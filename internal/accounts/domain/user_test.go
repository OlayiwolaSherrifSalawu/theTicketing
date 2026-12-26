package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestSignUpValidated(t *testing.T) {
	tests := []struct {
		in    SignUp
		field string
	}{
		{SignUp{"ola", "Ola@Example.com ", "password1"}, ""},
		{SignUp{"ol", "ola@example.com", "password1"}, "userName"},
		{SignUp{"ola", "not-an-email", "password1"}, "emailAddress"},
		{SignUp{"ola", "Ola <ola@example.com>", "password1"}, "emailAddress"},
		{SignUp{"ola", "ola@example.com", "short"}, "password"},
		{SignUp{"ola", "ola@example.com", strings.Repeat("x", 73)}, "password"},
	}
	for _, tt := range tests {
		_, err := tt.in.Validated()
		got := ""
		var invalid *InvalidError
		if errors.As(err, &invalid) {
			got = invalid.Field
		}
		if got != tt.field {
			t.Errorf("%+v: field = %q, want %q", tt.in, got, tt.field)
		}
	}
	s, err := SignUp{" ola ", "  Ola@Example.com ", "password1"}.Validated()
	if err != nil || s.EmailAddress != "ola@example.com" || s.UserName != "ola" {
		t.Errorf("not tidied up: %+v, %v", s, err)
	}
}

func TestSuggestedUserName(t *testing.T) {
	for name, want := range map[string]string{"Ada": "ada", "Ada Obi-Eze": "adaobieze", "Adébáyò": "adébáyò", "Al": "", "": "", strings.Repeat("x", 51): ""} {
		if got := (GoogleUser{Name: name, EmailAddress: "private@example.com"}).SuggestedUserName(); got != want {
			t.Errorf("%q suggests %q, want %q", name, got, want)
		}
	}
}

func TestModerator(t *testing.T) {
	if none := NewModerator(" "); none.Is(&User{}) || none.Is(nil) {
		t.Error("with no email set, nobody is the moderator")
	}
	m := NewModerator(" Boss@Example.com ")
	if !m.Is(&User{EmailAddress: "boss@example.com"}) || m.Is(&User{EmailAddress: "ada@example.com"}) || m.Is(nil) {
		t.Error("only the named account is the moderator")
	}
}
