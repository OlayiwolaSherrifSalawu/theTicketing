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
		{SignUp{"ola", "Ola@Example.com ", "plum-kettle-42"}, ""},
		{SignUp{"ol", "ola@example.com", "plum-kettle-42"}, "userName"},
		{SignUp{"ola", "not-an-email", "plum-kettle-42"}, "emailAddress"},
		{SignUp{"ola", "Ola <ola@example.com>", "plum-kettle-42"}, "emailAddress"},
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
	s, err := SignUp{" ola ", "  Ola@Example.com ", "plum-kettle-42"}.Validated()
	if err != nil || s.EmailAddress != "ola@example.com" || s.UserName != "ola" {
		t.Errorf("not tidied up: %+v, %v", s, err)
	}
}

func TestCheckPassword(t *testing.T) {
	about := []string{"olayiwola", "sherrif.salawu@example.com"}
	for _, weak := range []string{
		"", "short", "ninechars", "password123", "Password123!", "P@ssw0rd2027", "passwordpassword", "1234567890", "0987654321",
		"qwertyuiop", "qwerty12345", "aaaaaaaaaaaa", "abcabcabcabc", "Lagos2027!", "iloveyou123", "jesus12345",
		"Olayiwola1!", "0l@yiwola123", "salawu12345", "1q2w3e4r5t", "welcome2027", strings.Repeat("xkcd-plum-", 8),
	} {
		var invalid *InvalidError
		if err := CheckPassword(weak, about...); !errors.As(err, &invalid) || invalid.Field != "password" {
			t.Errorf("%q is allowed", weak)
		}
	}
	for _, good := range []string{
		"plum-kettle-42", "amber ladder seven", "correct-horse", "correcthorsebatterystaple", "mysecretdog-in-kano", "vT9#kq2!Lw", "ọ̀nà-ilé-ẹ̀kọ́-wa",
	} {
		if err := CheckPassword(good, about...); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	// What is easy to guess depends on whose account it is.
	if CheckPassword("adaobieze2027") != nil || CheckPassword("adaobieze2027", "adaobieze") == nil {
		t.Error("the username isn't taken into account")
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
