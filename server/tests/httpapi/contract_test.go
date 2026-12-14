package httpapi_test

// Contract tests record the status, headers and body of every route and error
// case, end to end, so that restructuring the server cannot change them.
// Regenerate testdata/contract.golden only for an intended API change:
//
//	go test ./internal/httpapi -run TestContract -update

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"concert-booking/server/internal/database"
	"concert-booking/server/tests/testdb"
)

var update = flag.Bool("update", false, "rewrite the golden file")

const (
	goldenFile = "testdata/contract.golden"
	missingID  = "00000000-0000-0000-0000-000000000000"
)

var (
	uuidRe   = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	timeRe   = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)`)
	cursorRe = regexp.MustCompile(`"nextCursor":"[^"]+"`)
)

type recorder struct {
	t       *testing.T
	out     strings.Builder
	eventID []string // replaced by stable names in the record
	tag     string   // random search tag, replaced likewise
}

// do sends one request and appends the response to the record.
func (r *recorder) do(app http.Handler, name, method, target, body string, headers ...string) *httptest.ResponseRecorder {
	r.t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	fmt.Fprintf(&r.out, "=== %s\n%d\n", name, rec.Code)
	var keys []string
	for k := range rec.Header() {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		fmt.Fprintf(&r.out, "%s: %s\n", k, strings.Join(rec.Header()[k], ", "))
	}
	text := strings.TrimRight(rec.Body.String(), "\n")
	text = strings.ReplaceAll(text, r.tag, "<tag>")
	for i, id := range r.eventID {
		text = strings.ReplaceAll(text, id, fmt.Sprintf("<event%d>", i+1))
	}
	text = uuidRe.ReplaceAllStringFunc(text, func(id string) string {
		if id == missingID {
			return id
		}
		return "<uuid>"
	})
	text = timeRe.ReplaceAllString(text, "<time>")
	text = cursorRe.ReplaceAllString(text, `"nextCursor":"<cursor>"`)
	fmt.Fprintf(&r.out, "%s\n\n", text)
	return rec
}

func (r *recorder) book(app http.Handler, name, key, body string) {
	r.t.Helper()
	var headers []string
	if key != "" {
		headers = []string{"Idempotency-Key", key}
	}
	r.do(app, name, http.MethodPost, "/api/bookings", body, headers...)
}

func TestContract(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	app := newApp(pool)
	r := &recorder{t: t}

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("exec %q: %v", sql, err)
		}
	}

	// Two events that only this test's search finds, in a fixed order.
	tag := fmt.Sprintf("contract%d", time.Now().UnixNano())
	first := testdb.NewFixture(t, map[string]int{"VIP": 10, "FRONT_ROW": 2, "GA": 30})
	second := testdb.NewFixture(t, map[string]int{"GA": 1})
	r.eventID = []string{first.EventID, second.EventID}
	r.tag = tag
	exec(`UPDATE events SET name = $2, starts_at = now() + interval '10 days' WHERE id = $1`, first.EventID, tag)
	exec(`UPDATE events SET name = $2, starts_at = now() + interval '20 days' WHERE id = $1`, second.EventID, tag)

	// Routing, health and CORS.
	r.do(app, "health", "GET", "/healthz", "")
	r.do(app, "unknown route", "GET", "/nope", "")
	r.do(app, "preflight", "OPTIONS", "/api/bookings", "", "Origin", "http://app.example")

	// Catalog.
	r.do(app, "list", "GET", "/api/events?q="+tag, "", "Origin", "http://app.example")
	r.do(app, "list empty", "GET", "/api/events?q="+tag+"none", "")
	page := r.do(app, "list page 1", "GET", "/api/events?limit=1&q="+tag, "")
	var list struct{ NextCursor string }
	if err := json.Unmarshal(page.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	r.do(app, "list page 2", "GET", "/api/events?limit=1&q="+tag+"&cursor="+list.NextCursor, "")
	r.do(app, "cursor of another search", "GET", "/api/events?cursor="+list.NextCursor, "")
	for _, q := range []string{"limit=0", "limit=51", "q=%00", "startsFrom=2027-01-01", "startsBefore=x", "cursor=nonsense"} {
		r.do(app, "list "+q, "GET", "/api/events?"+q, "")
	}
	r.do(app, "get", "GET", "/api/events/"+strings.ToUpper(first.EventID), "")
	r.do(app, "get malformed id", "GET", "/api/events/not-a-uuid", "")
	r.do(app, "get unknown id", "GET", "/api/events/"+missingID, "")

	// Bookings.
	body := func(eventID, rest string) string {
		return `{"eventId":"` + eventID + `","mockUserId":"` + first.UserID + `",` + rest + `}`
	}
	items := body(first.EventID, `"email":"Fan@Example.COM","items":[{"tier":"GA","quantity":2},{"tier":"VIP","quantity":1}]`)
	legacy := body(first.EventID, `"tier":"VIP","quantity":2`)
	declined := body(first.EventID, `"tier":"GA","quantity":1,"simulatePaymentFailure":true`)
	declinedItems := body(first.EventID, `"email":"a@example.com","items":[{"tier":"GA","quantity":1}],"simulatePaymentFailure":true`)
	r.book(app, "confirmed", "k-items", items)
	r.book(app, "replay", "k-items", items)
	r.book(app, "key reused", "k-items", legacy)
	r.book(app, "confirmed legacy", "k-legacy", legacy)
	r.book(app, "declined legacy", "k-declined", declined)
	r.book(app, "declined replay", "k-declined", declined)
	r.book(app, "declined items", "k-declined-items", declinedItems)
	r.book(app, "insufficient", "k-short",
		body(first.EventID, `"items":[{"tier":"FRONT_ROW","quantity":3},{"tier":"VIP","quantity":7}]`))
	r.book(app, "unknown event", "k-404", body(missingID, `"tier":"VIP","quantity":1`))
	r.book(app, "unknown tier for event", "k-404-tier", body(second.EventID, `"tier":"VIP","quantity":1`))

	invalid := []struct{ name, key, body string }{
		{"no key and bad body fields", "", `{"eventId":"x"}`},
		{"key too long", strings.Repeat("k", 256), legacy},
		{"not json", "k", `{"eventId":`},
		{"trailing data", "k", legacy + `{}`},
		{"fractional quantity", "k", body(first.EventID, `"tier":"VIP","quantity":1.5`)},
		{"bad event id", "k", body("x", `"tier":"VIP","quantity":1`)},
		{"bad tier", "k", body(first.EventID, `"tier":"BOX","quantity":1`)},
		{"repeated tier", "k", body(first.EventID, `"items":[{"tier":"GA","quantity":1},{"tier":"GA","quantity":1}]`)},
		{"no items", "k", body(first.EventID, `"items":[]`)},
		{"both forms", "k", body(first.EventID, `"tier":"GA","items":[{"tier":"GA","quantity":1}]`)},
		{"over total", "k", body(first.EventID, `"items":[{"tier":"GA","quantity":6},{"tier":"VIP","quantity":5}]`)},
		{"empty user", "k", `{"eventId":"` + first.EventID + `","tier":"GA","quantity":1}`},
		{"bad email", "k", body(first.EventID, `"tier":"GA","quantity":1,"email":"nope"`)},
	}
	for _, c := range invalid {
		r.book(app, c.name, c.key, c.body)
	}

	// A lock held elsewhere for longer than lock_timeout.
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(ctx) //nolint:errcheck
	if _, err := holder.Exec(ctx,
		`SELECT 1 FROM ticket_inventory WHERE event_id = $1 FOR UPDATE`, second.EventID); err != nil {
		t.Fatal(err)
	}
	r.book(app, "service busy", "k-busy", body(second.EventID, `"tier":"GA","quantity":1`))
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	r.book(app, "retry after busy", "k-busy", body(second.EventID, `"tier":"GA","quantity":1`))
	r.book(app, "sold out", "k-sold", body(second.EventID, `"tier":"GA","quantity":1`))
	r.do(app, "list after sales", "GET", "/api/events?q="+tag, "")

	exec(`UPDATE events SET starts_at = now() - interval '1 minute' WHERE id = $1`, first.EventID)
	r.book(app, "event closed", "k-closed", legacy)
	r.book(app, "replay after close", "k-legacy", legacy)

	recordAdmin(t, r, app, first.EventID, tag)

	// An unreachable database.
	broken, err := database.Connect(ctx, os.Getenv("TEST_DATABASE_URL"), 0)
	if err != nil {
		t.Fatal(err)
	}
	broken.Close()
	down := newApp(broken)
	r.do(down, "health down", "GET", "/healthz", "")
	r.do(down, "list down", "GET", "/api/events", "")
	r.do(down, "get down", "GET", "/api/events/"+missingID, "")
	r.book(down, "booking down", "k-down", legacy)
	r.do(down, "admin list down", "GET", "/api/admin/events", "", "Authorization", "Bearer "+adminKey)

	if *update {
		if err := os.WriteFile(goldenFile, []byte(r.out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(goldenFile)
	if err != nil {
		t.Fatal(err)
	}
	compare(t, r.out.String(), strings.ReplaceAll(string(want), "\r\n", "\n"))
}

// compare reports the first recorded response that differs.
func compare(t *testing.T, got, want string) {
	t.Helper()
	g, w := strings.Split(got, "\n\n"), strings.Split(want, "\n\n")
	for i := range min(len(g), len(w)) {
		if g[i] != w[i] {
			t.Fatalf("response %d differs\n--- got\n%s\n--- want\n%s", i, g[i], w[i])
		}
	}
	if len(g) != len(w) {
		t.Fatalf("got %d responses, want %d", len(g), len(w))
	}
}

// A record written by the previous deployment still replays byte for byte. The
// hash is literal, so a change to request hashing fails here.
func TestReplayOfEarlierRecord(t *testing.T) {
	f := testdb.NewFixture(t, nil)
	const stored = `{"booking": {"id": "earlier", "status": "confirmed"}}`
	if _, err := f.Pool.Exec(context.Background(), `
		INSERT INTO idempotency_records (mock_user_id, idempotency_key, request_hash, response_status, response_body)
		VALUES ($1, 'k-old', $2, 201, $3)`,
		f.UserID, "faa1ba54ddf643007b0b560c5fcd2df1be6efad81848a0e18dcffc44a99054fe", stored); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/bookings", strings.NewReader(
		`{"eventId":"4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10","tier":"VIP","quantity":2,"mockUserId":"`+f.UserID+`"}`))
	req.Header.Set("Idempotency-Key", "k-old")
	rec := httptest.NewRecorder()
	newApp(f.Pool).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated || rec.Body.String() != stored || rec.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("got %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
}

// recordAdmin records the admin routes. The first event has bookings by now.
func recordAdmin(t *testing.T, r *recorder, app http.Handler, firstID, tag string) {
	t.Helper()
	auth := []string{"Authorization", "Bearer " + adminKey}
	admin := func(name, method, target, body string) *httptest.ResponseRecorder {
		t.Helper()
		return r.do(app, name, method, target, body, auth...)
	}

	r.do(app, "admin without key", "GET", "/api/admin/events", "")
	r.do(app, "admin wrong key", "GET", "/api/admin/events", "", "Authorization", "Bearer "+strings.Repeat("x", 40))
	r.do(app, "admin preflight", "OPTIONS", "/api/admin/events", "", "Origin", "http://app.example")
	admin("admin unknown route", "GET", "/api/admin/nope", "")

	// Events.
	admin("admin list", "GET", "/api/admin/events?q="+tag, "")
	page := admin("admin list page 1", "GET", "/api/admin/events?limit=1&q="+tag, "")
	var list struct{ NextCursor string }
	if err := json.Unmarshal(page.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	admin("admin list page 2", "GET", "/api/admin/events?limit=1&q="+tag+"&cursor="+list.NextCursor, "")
	admin("admin catalog cursor", "GET", "/api/admin/events?cursor="+list.NextCursor, "")
	admin("admin get", "GET", "/api/admin/events/"+firstID, "")
	admin("admin get unknown", "GET", "/api/admin/events/"+missingID, "")

	eventID := "0b8d9c44-2f61-4c3e-a7a5-" + fmt.Sprintf("%012d", time.Now().UnixNano()%1e12)
	testdb.CleanupEvent(t, eventID)
	startsAt := time.Now().UTC().Add(30 * 24 * time.Hour).Format("2006-01-02T15:04")
	create := func(categories string) string {
		return `{"id":"` + eventID + `","name":"` + tag + ` admin","venue":"` + testdb.Venue() +
			`","startsAtLocal":"` + startsAt + `","timeZone":"UTC","categories":[` + categories + `]}`
	}
	valid := create(`{"name":"VIP Lounge","quantity":20,"priceCents":15000},{"name":"Floor","quantity":100,"priceCents":8950}`)
	admin("admin create", "POST", "/api/admin/events", valid)
	admin("admin create repeat", "POST", "/api/admin/events", valid)
	admin("admin create conflict", "POST", "/api/admin/events", create(`{"name":"Floor","quantity":5,"priceCents":100}`))
	for _, c := range []struct{ name, body string }{
		{"admin create not json", `{"id":`},
		{"admin create no categories", create(``)},
		{"admin create duplicate name", create(`{"name":"Floor","quantity":1,"priceCents":100},{"name":"floor","quantity":1,"priceCents":100}`)},
		{"admin create zero price", create(`{"name":"Floor","quantity":1,"priceCents":0}`)},
		{"admin create bad zone", strings.Replace(valid, `"UTC"`, `"Mars/Base"`, 1)},
		{"admin create past", strings.Replace(valid, startsAt, "2020-01-01T20:00", 1)},
	} {
		admin(c.name, "POST", "/api/admin/events", c.body)
	}

	// Bookings.
	search := func(rest string) string { return `{"eventId":"` + firstID + `"` + rest + `}` }
	admin("admin bookings", "POST", "/api/admin/bookings/search", search(``))
	admin("admin bookings declined", "POST", "/api/admin/bookings/search", search(`,"status":"payment_failed"`))
	found := admin("admin bookings by email", "POST", "/api/admin/bookings/search", search(`,"query":"FAN@exa"`))
	var bookings struct{ Bookings []struct{ ID string } }
	if err := json.Unmarshal(found.Body.Bytes(), &bookings); err != nil || len(bookings.Bookings) != 1 {
		t.Fatalf("search by email: %v %s", err, found.Body)
	}
	id := bookings.Bookings[0].ID
	admin("admin bookings by id", "POST", "/api/admin/bookings/search", `{"query":"`+strings.ToUpper(id)+`"}`)
	admin("admin bookings by id prefix", "POST", "/api/admin/bookings/search", search(`,"query":"`+id[:8]+`"`))
	page = admin("admin bookings page 1", "POST", "/api/admin/bookings/search", search(`,"limit":2`))
	if err := json.Unmarshal(page.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	admin("admin bookings page 2", "POST", "/api/admin/bookings/search", search(`,"limit":2,"cursor":"`+list.NextCursor+`"`))
	admin("admin bookings cursor of another search", "POST", "/api/admin/bookings/search", `{"limit":2,"cursor":"`+list.NextCursor+`"}`)
	for _, c := range []struct{ name, body string }{
		{"admin bookings not json", `[1]`},
		{"admin bookings short query", `{"query":"ab"}`},
		{"admin bookings bad status", `{"status":"refunded"}`},
		{"admin bookings bad event", `{"eventId":"x"}`},
		{"admin bookings limit", `{"limit":101}`},
	} {
		admin(c.name, "POST", "/api/admin/bookings/search", c.body)
	}
	admin("admin booking", "GET", "/api/admin/bookings/"+id, "")
	admin("admin booking unknown", "GET", "/api/admin/bookings/"+missingID, "")
	admin("admin booking malformed", "GET", "/api/admin/bookings/nope", "")
}
