package httpurl

import "testing"

func TestParse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want bool
	}{
		{"http://localhost:3000/hooks", true},
		{"https://hooks.test/h?q=1#f", true},
		{"HTTPS://A.test:443/h", true},
		{"http://[::1]:9/h", true},
		{"http://user@a/h", true},
		{"http://", false},
		{"http:///h", false},
		{"ftp://x", false},
		{"http://a b/", false},
		{"localhost:3000/x", false},
		{"/relative", false},
		{"http://a:x/h", false},
		{"http://a/%zz", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			if _, got := Parse(tt.in); got != tt.want {
				t.Errorf("Parse(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
