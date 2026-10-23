package server

import "testing"

func TestCapitalize(t *testing.T) {
	for in, want := range map[string]string{"issue": "Issue", "epic": "Epic", "": "", "élan": "Élan", "Epic": "Epic"} {
		if got := capitalize(in); got != want {
			t.Errorf("capitalize(%q)=%q want %q", in, got, want)
		}
	}
}
