// Command loadtest runs the load and oversell checks of spec 02 §5 against one
// or more running API instances. It books tickets, so their database must be a
// throwaway one seeded with scripts/seed_load.sql.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	contendedEvent = "10adc000-0000-4000-8000-000000000001"
	loadPrefix     = "10ad0000-"

	readLimit    = 200 * time.Millisecond
	bookingLimit = 500 * time.Millisecond
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	urls := flag.String("urls", "http://localhost:8080", "comma-separated API base URLs; requests alternate between them")
	concurrency := flag.Int("c", 50, "concurrent requests")
	requests := flag.Int("n", 2000, "requests per scenario")
	flag.Parse()
	if *concurrency < 1 || *requests < 1 {
		return errors.New("-c and -n must be at least 1")
	}

	c := &client{
		bases: strings.Split(*urls, ","),
		http: &http.Client{
			Timeout:   10 * time.Second,
			Transport: &http.Transport{MaxIdleConnsPerHost: *concurrency},
		},
	}

	// Fails on a database without the load seed, before anything is booked.
	before, err := c.event(ctx, contendedEvent)
	if err != nil {
		return fmt.Errorf("find the contended event (is the load seed applied?): %w", err)
	}
	ids, cursors, err := c.sample(ctx, 20)
	if err != nil {
		return fmt.Errorf("sample events: %w", err)
	}

	pick := func(values []string) string { return values[mrand.IntN(len(values))] }
	scenarios := []struct {
		name  string
		limit time.Duration
		send  func(ctx context.Context, i int) (int, error)
	}{
		{"list, first page", readLimit, func(ctx context.Context, i int) (int, error) {
			return c.get(ctx, i, "/api/events")
		}},
		{"list, deeper pages", readLimit, func(ctx context.Context, i int) (int, error) {
			return c.get(ctx, i, "/api/events?limit=50&cursor="+url.QueryEscape(pick(cursors)))
		}},
		{"name search", readLimit, func(ctx context.Context, i int) (int, error) {
			return c.get(ctx, i, "/api/events?q="+url.QueryEscape(fmt.Sprintf("show %d", 1000+mrand.IntN(9000))))
		}},
		{"event detail", readLimit, func(ctx context.Context, i int) (int, error) {
			return c.get(ctx, i, "/api/events/"+pick(ids))
		}},
		{"booking, spread", bookingLimit, func(ctx context.Context, i int) (int, error) {
			res, err := c.book(ctx, i, newKey(), pick(ids), []item{{"GA", 1}, {"VIP", 1}})
			return res.status, err
		}},
		{"booking, one hot event", bookingLimit, func(ctx context.Context, i int) (int, error) {
			res, err := c.book(ctx, i, newKey(), ids[0], []item{{"GA", 1}, {"VIP", 1}})
			return res.status, err
		}},
	}

	fmt.Printf("%d instance(s), %d concurrent, %d requests per scenario\n\n", len(c.bases), *concurrency, *requests)
	fmt.Printf("%-24s %9s %9s %9s %8s  %s\n", "scenario", "p50", "p95", "p99", "req/s", "result")
	failed := false
	for _, s := range scenarios {
		start := time.Now()
		took := make([]time.Duration, *requests)
		var mu sync.Mutex
		bad := map[string]int{}
		parallel(*requests, *concurrency, func(i int) {
			began := time.Now()
			status, err := s.send(ctx, i)
			took[i] = time.Since(began)
			if err == nil && status < 300 {
				return
			}
			reason := fmt.Sprintf("status %d", status)
			if err != nil {
				reason = err.Error()
			}
			mu.Lock()
			defer mu.Unlock()
			bad[reason]++
		})
		if err := ctx.Err(); err != nil {
			return err
		}
		elapsed := time.Since(start)
		slices.Sort(took)

		result := "ok"
		if p95 := percentile(took, 95); p95 > s.limit {
			result, failed = fmt.Sprintf("p95 over %s", s.limit), true
		}
		if len(bad) > 0 {
			result, failed = fmt.Sprintf("errors: %v", bad), true
		}
		fmt.Printf("%-24s %9s %9s %9s %8.0f  %s\n", s.name,
			round(percentile(took, 50)), round(percentile(took, 95)), round(percentile(took, 99)),
			float64(*requests)/elapsed.Seconds(), result)
	}

	fmt.Println()
	if err := c.checkOversell(ctx, before, *concurrency); err != nil {
		return fmt.Errorf("oversell check: %w", err)
	}
	if err := c.checkDuplicateKey(ctx, ids[1], *concurrency); err != nil {
		return fmt.Errorf("duplicate key check: %w", err)
	}
	if failed {
		return errors.New("some scenarios missed their limits")
	}
	return nil
}

// checkOversell asks for far more seats of one event than exist, with the tiers
// in alternating order, and checks that every seat is accounted for.
func (c *client) checkOversell(ctx context.Context, before event, concurrency int) error {
	const attempts = 600
	var mu sync.Mutex
	booked := map[string]int{}
	statuses := map[int]int{}
	var firstErr error

	parallel(attempts, concurrency, func(i int) {
		items := []item{{"VIP", 2}, {"FRONT_ROW", 2}, {"GA", 5}}
		if i%2 == 1 {
			slices.Reverse(items)
		}
		// Every third request leaves out a tier, so lock sets only overlap.
		if i%3 == 0 {
			items = items[:2]
		}
		res, err := c.book(ctx, i, newKey(), contendedEvent, items)

		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			firstErr = err
			return
		}
		statuses[res.status]++
		if res.status == http.StatusCreated {
			for _, it := range items {
				booked[it.Tier] += it.Quantity
			}
		}
	})
	if firstErr != nil {
		return firstErr
	}
	if other := attempts - statuses[http.StatusCreated] - statuses[http.StatusConflict]; other != 0 {
		return fmt.Errorf("want only 201 and 409, got %v", statuses)
	}

	after, err := c.event(ctx, contendedEvent)
	if err != nil {
		return err
	}
	start := before.available()
	for tier, left := range after.available() {
		if left < 0 || start[tier]-left != booked[tier] {
			return fmt.Errorf("%s: had %d, confirmed %d, %d left", tier, start[tier], booked[tier], left)
		}
		fmt.Printf("oversell check  %-9s had %3d, confirmed %3d, left %3d\n", tier, start[tier], booked[tier], left)
	}
	fmt.Printf("oversell check  %d confirmed, %d refused as sold out: ok\n", statuses[201], statuses[409])
	return nil
}

// checkDuplicateKey sends one booking many times at once, across instances, and
// checks that they all answer with the same booking.
func (c *client) checkDuplicateKey(ctx context.Context, eventID string, concurrency int) error {
	key := newKey()
	var mu sync.Mutex
	bodies := map[string]int{}
	var firstErr error

	parallel(concurrency, concurrency, func(i int) {
		res, err := c.book(ctx, i, key, eventID, []item{{"GA", 1}})
		mu.Lock()
		defer mu.Unlock()
		switch {
		case err != nil:
			firstErr = err
		case res.status != http.StatusCreated:
			firstErr = fmt.Errorf("status %d: %s", res.status, res.body)
		default:
			bodies[res.body]++
		}
	})
	if firstErr != nil {
		return firstErr
	}
	if len(bodies) != 1 {
		return fmt.Errorf("one key produced %d different bookings", len(bodies))
	}
	fmt.Printf("duplicate key   %d requests, 1 booking: ok\n", concurrency)
	return nil
}

type client struct {
	bases []string
	http  *http.Client
}

type item struct {
	Tier     string `json:"tier"`
	Quantity int    `json:"quantity"`
}

type event struct {
	Tiers []struct {
		Tier              string `json:"tier"`
		AvailableQuantity int    `json:"availableQuantity"`
	} `json:"tiers"`
}

func (e event) available() map[string]int {
	left := map[string]int{}
	for _, t := range e.Tiers {
		left[t.Tier] = t.AvailableQuantity
	}
	return left
}

type response struct {
	status int
	body   string
}

// do sends a request to the i-th instance in turn and reads the whole body, so
// that the measured time covers it and the connection is reused.
func (c *client) do(ctx context.Context, i int, method, path, key string, body []byte) (response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.bases[i%len(c.bases)]+path, bytes.NewReader(body))
	if err != nil {
		return response{}, fmt.Errorf("build request: %w", err)
	}
	if key != "" {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return response{}, fmt.Errorf("send request: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return response{}, fmt.Errorf("read response: %w", err)
	}
	return response{res.StatusCode, string(data)}, nil
}

func (c *client) get(ctx context.Context, i int, path string) (int, error) {
	res, err := c.do(ctx, i, http.MethodGet, path, "", nil)
	return res.status, err
}

func (c *client) getJSON(ctx context.Context, path string, into any) error {
	res, err := c.do(ctx, 0, http.MethodGet, path, "", nil)
	if err != nil {
		return err
	}
	if res.status != http.StatusOK {
		return fmt.Errorf("GET %s: status %d", path, res.status)
	}
	if err := json.Unmarshal([]byte(res.body), into); err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	return nil
}

func (c *client) event(ctx context.Context, id string) (event, error) {
	var body struct {
		Event event `json:"event"`
	}
	err := c.getJSON(ctx, "/api/events/"+id, &body)
	return body.Event, err
}

// sample walks the first pages of the list, returning the load-test event IDs
// and cursors found there.
func (c *client) sample(ctx context.Context, pages int) (ids, cursors []string, err error) {
	path := "/api/events?limit=50"
	for range pages {
		var page struct {
			Events []struct {
				ID string `json:"id"`
			} `json:"events"`
			NextCursor *string `json:"nextCursor"`
		}
		if err := c.getJSON(ctx, path, &page); err != nil {
			return nil, nil, err
		}
		for _, e := range page.Events {
			if strings.HasPrefix(e.ID, loadPrefix) {
				ids = append(ids, e.ID)
			}
		}
		if page.NextCursor == nil {
			break
		}
		cursors = append(cursors, *page.NextCursor)
		path = "/api/events?limit=50&cursor=" + url.QueryEscape(*page.NextCursor)
	}
	if len(ids) < 2 || len(cursors) == 0 {
		return nil, nil, errors.New("too few load-test events")
	}
	return ids, cursors, nil
}

func (c *client) book(ctx context.Context, i int, key, eventID string, items []item) (response, error) {
	body, err := json.Marshal(map[string]any{
		"eventId":    eventID,
		"items":      items,
		"mockUserId": "loadtest",
		"email":      "loadtest@example.com",
	})
	if err != nil {
		return response{}, fmt.Errorf("encode booking: %w", err)
	}
	return c.do(ctx, i, http.MethodPost, "/api/bookings", key, body)
}

// newKey returns a random idempotency key.
func newKey() string {
	var b [16]byte
	// Read never returns an error on the platforms Go supports.
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// parallel calls fn for 0..n-1 with at most limit calls running.
func parallel(n, limit int, fn func(i int)) {
	var wg sync.WaitGroup
	next := make(chan int)
	for range min(n, limit) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				fn(i)
			}
		}()
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
}

// percentile returns the p-th percentile of sorted, by the nearest-rank method.
func percentile(sorted []time.Duration, p int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	rank := (p*len(sorted) + 99) / 100
	return sorted[max(rank, 1)-1]
}

func round(d time.Duration) time.Duration {
	return d.Round(100 * time.Microsecond)
}
