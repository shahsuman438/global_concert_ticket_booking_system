package event_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"concert-booking/server/internal/common"

	. "concert-booking/server/internal/event"
)

func TestCategoryCode(t *testing.T) {
	cases := map[string]string{
		"VIP":                          "VIP",
		"Floor Standing":               "FLOOR_STANDING",
		"  balcony -- left! ":          "BALCONY_LEFT",
		"Row 1/2":                      "ROW_1_2",
		"Früh":                         "FR_H",
		"★★★":                          "CATEGORY",
		strings.Repeat("ab", 20):       strings.Repeat("AB", 16),
		strings.Repeat("a", 31) + " b": strings.Repeat("A", 31),
	}
	for name, want := range cases {
		if got := CategoryCode(name); got != want {
			t.Errorf("CategoryCode(%q) = %q, want %q", name, got, want)
		}
	}
}

var now = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

func validCreate() CreateRequest {
	return CreateRequest{
		ID:            "0B8D9C44-2F61-4C3E-A7A5-8F1D2E3C4B5A",
		Name:          " Aurora Nights ",
		Venue:         "Madison Square Garden",
		StartsAtLocal: "2027-03-01T20:00",
		TimeZone:      "America/New_York",
		Categories: []CategoryInput{
			{Name: "VIP", Quantity: 200, PriceCents: 15000},
			{Name: "Floor Standing", Quantity: 2000, PriceCents: 8950},
		},
	}
}

func validate(r CreateRequest) (NewEvent, error) {
	r.Normalize()
	return r.Validate(now)
}

func TestValidateCreate(t *testing.T) {
	e, err := validate(validCreate())
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != "0b8d9c44-2f61-4c3e-a7a5-8f1d2e3c4b5a" || e.Name != "Aurora Nights" {
		t.Fatalf("not normalized: %+v", e)
	}
	if want := time.Date(2027, 3, 2, 1, 0, 0, 0, time.UTC); !e.StartsAt.Equal(want) {
		t.Fatalf("startsAt = %s, want %s", e.StartsAt.UTC(), want)
	}
	if e.Categories[1].Code != "FLOOR_STANDING" || e.Categories[1].PriceCents != 8950 {
		t.Fatalf("categories = %+v", e.Categories)
	}
}

func TestValidateCreateRejects(t *testing.T) {
	cases := map[string]func(*CreateRequest){
		"bad id":           func(r *CreateRequest) { r.ID = "event-1" },
		"empty name":       func(r *CreateRequest) { r.Name = "  " },
		"long name":        func(r *CreateRequest) { r.Name = strings.Repeat("n", 201) },
		"control in venue": func(r *CreateRequest) { r.Venue = "Hall\x07" },
		"no zone":          func(r *CreateRequest) { r.TimeZone = "" },
		"local zone":       func(r *CreateRequest) { r.TimeZone = "Local" },
		"unknown zone":     func(r *CreateRequest) { r.TimeZone = "Mars/Base" },
		"bad time":         func(r *CreateRequest) { r.StartsAtLocal = "2027-03-01 20:00" },
		"seconds":          func(r *CreateRequest) { r.StartsAtLocal = "2027-03-01T20:00:00" },
		"past":             func(r *CreateRequest) { r.StartsAtLocal = "2026-12-31T20:00" },
		"over two years":   func(r *CreateRequest) { r.StartsAtLocal = "2029-01-02T20:00" },
		"no categories":    func(r *CreateRequest) { r.Categories = nil },
		"eleven categories": func(r *CreateRequest) {
			r.Categories = nil
			for i := range 11 {
				r.Categories = append(r.Categories, CategoryInput{Name: strings.Repeat("c", i+1), Quantity: 1, PriceCents: 1})
			}
		},
		"duplicate name":  func(r *CreateRequest) { r.Categories[1].Name = " vip " },
		"long category":   func(r *CreateRequest) { r.Categories[0].Name = strings.Repeat("c", 41) },
		"zero quantity":   func(r *CreateRequest) { r.Categories[0].Quantity = 0 },
		"quantity 100001": func(r *CreateRequest) { r.Categories[0].Quantity = 100_001 },
		"zero price":      func(r *CreateRequest) { r.Categories[0].PriceCents = 0 },
		"price too high":  func(r *CreateRequest) { r.Categories[0].PriceCents = 1_000_001 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			r := validCreate()
			mutate(&r)
			_, err := validate(r)
			var de *common.Error
			if !errors.As(err, &de) || de.Code != common.CodeInvalidRequest {
				t.Fatalf("want INVALID_REQUEST, got %v", err)
			}
		})
	}
}

func TestValidateCreateLimitsAccepted(t *testing.T) {
	r := validCreate()
	r.Categories = nil
	for i := range 10 {
		r.Categories = append(r.Categories, CategoryInput{Name: strings.Repeat("c", i+1), Quantity: 100_000, PriceCents: 1_000_000})
	}
	r.Categories[0].PriceCents = 1
	if _, err := validate(r); err != nil {
		t.Fatal(err)
	}
}

// Names that give the same code get _2, _3, … in their order.
func TestValidateCreateMakesCodesUnique(t *testing.T) {
	r := validCreate()
	r.Categories = []CategoryInput{
		{Name: "VIP!", Quantity: 1, PriceCents: 1},
		{Name: "VIP?", Quantity: 1, PriceCents: 1},
		{Name: "V.I.P", Quantity: 1, PriceCents: 1},
		{Name: strings.Repeat("x", 32), Quantity: 1, PriceCents: 1},
		{Name: strings.Repeat("x", 33), Quantity: 1, PriceCents: 1},
	}
	e, err := validate(r)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, c := range e.Categories {
		codes = append(codes, c.Code)
	}
	want := "VIP,VIP_2,V_I_P," + strings.Repeat("X", 32) + "," + strings.Repeat("X", 30) + "_2"
	if got := strings.Join(codes, ","); got != want {
		t.Fatalf("codes = %s, want %s", got, want)
	}
}

func TestParseLocalTime(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		local string
		want  time.Time // zero means rejected
	}{
		{"2027-01-15T20:00", time.Date(2027, 1, 16, 1, 0, 0, 0, time.UTC)},
		{"2027-07-15T20:00", time.Date(2027, 7, 16, 0, 0, 0, 0, time.UTC)},
		// Clocks go forward from 02:00 to 03:00 on 14 March 2027.
		{"2027-03-14T02:30", time.Time{}},
		{"2027-03-14T03:00", time.Date(2027, 3, 14, 7, 0, 0, 0, time.UTC)},
		// Clocks go back from 02:00 to 01:00 on 7 November 2027: the earlier 01:30.
		{"2027-11-07T01:30", time.Date(2027, 11, 7, 5, 30, 0, 0, time.UTC)},
		{"2027-02-30T20:00", time.Time{}},
	}
	for _, tc := range cases {
		got, err := ParseLocalTime(tc.local, ny)
		if tc.want.IsZero() {
			if err == nil {
				t.Errorf("%s: want error, got %s", tc.local, got.UTC())
			}
			continue
		}
		if err != nil || !got.Equal(tc.want) {
			t.Errorf("%s: got %s %v, want %s", tc.local, got.UTC(), err, tc.want)
		}
	}
}
