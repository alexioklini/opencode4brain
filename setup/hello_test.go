package main

import "testing"

func TestFirstName(t *testing.T) {
	for in, want := range map[string]string{
		"Anna Muster":                       "Anna",
		"Muster, Anna":                      "Anna",
		"Hans Peter Wimmer":                 "Hans",
		"Jean-Luc Picard":                   "Jean-Luc",
		"Zoë Schubertová":                   "Zoë",
		"  Ödön  ":                          "Ödön",
		"alexander":                         "",
		"MPyzel":                            "",
		"M. Pyzel":                          "",
		"abnahme-mac":                       "",
		"":                                  "",
		"ANNA MUSTER":                       "",
		"Anna2":                             "",
		"Muster,":                           "Muster",
		"Abcdefghijklmnopqrstuvwxyzabcdefg": "",
	} {
		if got := firstName(in); got != want {
			t.Errorf("firstName(%q) = %q, want %q", in, got, want)
		}
	}
}

// The router's person wins; a display name that is only the login does not count; then the account.
func TestPickHelloName(t *testing.T) {
	acc := func() string { return "Muster, Bernd" }
	none := func() string { return "" }
	withUser := func(name, display string) *deviceStatus {
		return &deviceStatus{User: &userInfo{Name: name, DisplayName: display}}
	}
	cases := []struct {
		s       *deviceStatus
		account func() string
		want    string
	}{
		{nil, acc, "Bernd"},
		{nil, none, ""},
		{withUser("amuster", "Anna Muster"), acc, "Anna"},
		{withUser("amuster", "amuster"), acc, "Bernd"},
		{withUser("Abnahme", "Abnahme"), none, ""},
		{withUser("x", "MPyzel"), acc, "Bernd"},
	}
	for i, c := range cases {
		if got := pickHelloName(c.s, c.account); got != c.want {
			t.Errorf("case %d: %q, want %q", i, got, c.want)
		}
	}
}
