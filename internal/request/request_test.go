package request

import "testing"

func TestParseTimestamp(t *testing.T) {
	tests := []struct {
		in      string
		seconds float64
		fromEnd bool
		ok      bool
	}{
		{"90", 90, false, true},
		{"300", 300, false, true}, // a leading component is unbounded
		{"1:30", 90, false, true},
		{"12:04:00", 43440, false, true},
		{"1:30.5", 90.5, false, true},
		{"-10", 10, true, true},
		{"-1:00", 60, true, true},
		{" 1:30 ", 90, false, true},
		{"", 0, false, false},
		{"1:2", 0, false, false},
		{"1:30:00:00", 0, false, false},
		{"abc", 0, false, false},
		{"1:3a", 0, false, false},
		{"1:60", 0, false, false},
		{"1:95", 0, false, false},
		{"1:60:00", 0, false, false},
		{"1:59:59", 7199, false, true},
	}
	for _, tt := range tests {
		seconds, fromEnd, ok := parseTimestamp(tt.in)
		if ok != tt.ok || (ok && (seconds != tt.seconds || fromEnd != tt.fromEnd)) {
			t.Errorf("parseTimestamp(%q) = %v, %v, %v; want %v, %v, %v",
				tt.in, seconds, fromEnd, ok, tt.seconds, tt.fromEnd, tt.ok)
		}
	}
}

func TestValidate(t *testing.T) {
	r := Request{Range: &Range{}, Auth: Auth{Mode: PastedCookies, Cookies: "# comment"}}
	p := r.Validate()
	if p.URL == "" || p.Range == "" || p.Cookies == "" || p.Output == "" || p.First() != p.URL {
		t.Fatalf("expected all four problems, URL first: %+v", p)
	}
	r.URL = "ftp://example.com/v"
	if r.Validate().URL == "" {
		t.Error("accepted non-HTTP link")
	}
	r.URL, r.OutputDir = "  http://example.com/v  ", "/tmp"
	r.Auth.Cookies = ".youtube.com\tTRUE\t/\tTRUE\t0\tSID\tvalue"
	for _, tc := range []struct {
		span  *Range
		valid bool
	}{
		{nil, true}, {&Range{Start: "1:00"}, true}, {&Range{End: "2:00"}, true},
		{&Range{"5:00", "-10"}, true}, {&Range{"1:00", "2:00"}, true},
		{&Range{"1:2", ""}, false}, {&Range{"2:00", "1:00"}, false}, {&Range{"1:00", "60"}, false},
	} {
		r.Range = tc.span
		p := r.Validate()
		if (p.Range == "") != tc.valid || p.First() != p.Range {
			t.Errorf("range %+v: unexpected problems %+v", tc.span, p)
		}
	}
}
