package compose

import "testing"

func TestParsePublished(t *testing.T) {
	cases := []struct {
		in   any
		want int
		ok   bool
	}{
		{"8081", 8081, true},
		{float64(5432), 5432, true},
		{"", 0, false},
		{"3000-3005", 0, false},
		{nil, 0, false},
	}
	for _, tc := range cases {
		got, ok := parsePublished(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("parsePublished(%v) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
