package people

import (
	"reflect"
	"testing"
)

func TestOwnerPhraseFromItemText(t *testing.T) {
	tests := []struct{ text, want string }{
		{"Priya to send the quote by Friday", "Priya"},
		{"Priya N. to send the quote", "Priya N."},
		{"@anita: audit colour contrast by Mon", "@anita"},
		{"Anita & Rahul to agree on the API", "Anita & Rahul"},
		{"Lena (with Priya) to collect feedback", "Lena (with Priya)"},
		{"Everyone to review", "Everyone"},
		{"Karan TO circulate the summary", "Karan"},
		{"circulate the summary", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := OwnerPhraseFromItemText(tt.text); got != tt.want {
			t.Errorf("OwnerPhraseFromItemText(%q) = %q, want %q", tt.text, got, tt.want)
		}
	}
}

func TestParseOwnerPhrase(t *testing.T) {
	tests := []struct {
		name       string
		phrase     string
		names      []string
		helpers    []string
		unassigned bool
	}{
		{"single", "Priya", []string{"Priya"}, nil, false},
		{"initial", "Priya N.", []string{"Priya N."}, nil, false},
		{"at alias with colon", "@anita:", []string{"anita"}, nil, false},
		{"ampersand", "Anita & Rahul", []string{"Anita", "Rahul"}, nil, false},
		{"comma and and", "Anita, Rahul and Sam", []string{"Anita", "Rahul", "Sam"}, nil, false},
		{"helper is not owner", "Lena (with Priya)", []string{"Lena"}, []string{"Priya"}, false},
		{"everyone", "Everyone", nil, nil, true},
		{"team", "Team", nil, nil, true},
		{"tbd lower", "tbd", nil, nil, true},
		{"someone", "Someone", nil, nil, true},
		{"empty", "", nil, nil, true},
		{"group mixed with name", "Anita and Team", []string{"Anita"}, nil, false},
		{"name containing and", "Andrew", []string{"Andrew"}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseOwnerPhrase(tt.phrase)
			if !reflect.DeepEqual(got.Names, tt.names) || !reflect.DeepEqual(got.Helpers, tt.helpers) || got.Unassigned != tt.unassigned {
				t.Errorf("ParseOwnerPhrase(%q) = %+v, want names=%v helpers=%v unassigned=%v", tt.phrase, got, tt.names, tt.helpers, tt.unassigned)
			}
		})
	}
}
