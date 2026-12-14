package booking_test

import (
	"errors"
	"strings"
	"testing"

	. "concert-booking/server/internal/booking"
)

func TestClassifyQuery(t *testing.T) {
	const id = "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10"
	cases := []struct {
		query string
		want  *QueryMatch // nil with wantErr false means "no query"
		err   bool
	}{
		{"", nil, false},
		{strings.ToUpper(id), &QueryMatch{ID: id}, false},
		{"4B7F", &QueryMatch{
			IDFrom: "4b7f0000-0000-0000-0000-000000000000",
			IDTo:   "4b7fffff-ffff-ffff-ffff-ffffffffffff",
			Email:  "4b7f",
		}, false},
		{"4b7f6c1e-8a", &QueryMatch{
			IDFrom: "4b7f6c1e-8a00-0000-0000-000000000000",
			IDTo:   "4b7f6c1e-8aff-ffff-ffff-ffffffffffff",
			Email:  "4b7f6c1e-8a",
		}, false},
		{"abc", &QueryMatch{Email: "abc"}, false},
		{"Fan@Example", &QueryMatch{Email: "fan@example"}, false},
		{"ab", nil, true},
		{strings.Repeat("a", 255), nil, true},
		{"a\x00b", nil, true},
	}
	for _, tc := range cases {
		got, err := ClassifyQuery(tc.query)
		if tc.err {
			var de *Error
			if !errors.As(err, &de) || de.Code != CodeInvalidRequest || strings.Contains(de.Message, tc.query) {
				t.Errorf("%q: want INVALID_REQUEST without the query, got %v", tc.query, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tc.query, err)
			continue
		}
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("%q: got %+v, want %+v", tc.query, got, tc.want)
		}
	}
}

func TestSearchRequestFilter(t *testing.T) {
	r := SearchRequest{EventID: " 4B7F6C1E-8A1D-4C55-9F0E-2A6F3C1D9E10 ", Status: "confirmed"}
	r.Normalize()
	f, err := r.Filter()
	if err != nil || f.Limit != DefaultSearchLimit || f.EventID != "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10" || f.Match != nil {
		t.Fatalf("got %+v %v", f, err)
	}
	for name, bad := range map[string]SearchRequest{
		"limit 101": {Limit: 101},
		"limit -1":  {Limit: -1},
		"event":     {EventID: "x"},
		"status":    {Status: "refunded"},
	} {
		if _, err := bad.Filter(); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
