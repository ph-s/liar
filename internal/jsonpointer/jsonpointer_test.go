package jsonpointer

import (
	"slices"
	"testing"
)

func TestParse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pointer string
		want    []string
		wantErr string
	}{
		{pointer: "", want: nil},
		{pointer: "/", want: []string{""}},
		{pointer: "/a/0", want: []string{"a", "0"}},
		{pointer: "/a~1b", want: []string{"a/b"}},
		{pointer: "/m~0n", want: []string{"m~n"}},
		{pointer: "/~01", want: []string{"~1"}},
		{pointer: "a", wantErr: `"a" is not a JSON pointer: it does not start with /`},
		{pointer: "/a~2", wantErr: `"a~2" is not a JSON pointer token: a ~ is written ~0, and a / ~1`},
		{pointer: "/a~", wantErr: `"a~" is not a JSON pointer token: a ~ is written ~0, and a / ~1`},
	}
	for _, tt := range tests {
		t.Run(tt.pointer, func(t *testing.T) {
			got, err := Parse(tt.pointer)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("Parse(%q) = %q, %v, want %q", tt.pointer, got, err, tt.want)
			}
			if tt.pointer != "" && Escape(Unescape(tt.pointer[1:])) != tt.pointer[1:] && len(got) == 1 {
				t.Errorf("Escape does not undo Unescape for %q", tt.pointer)
			}
		})
	}
}

func TestIndex(t *testing.T) {
	t.Parallel()
	tests := []struct {
		tok  string
		want int
		ok   bool
	}{
		{"0", 0, true}, {"12", 12, true}, {"01", 0, false}, {"-", 0, false}, {"", 0, false}, {"1a", 0, false},
	}
	for _, tt := range tests {
		if got, ok := Index(tt.tok); got != tt.want || ok != tt.ok {
			t.Errorf("Index(%q) = %d, %v, want %d, %v", tt.tok, got, ok, tt.want, tt.ok)
		}
	}
}
