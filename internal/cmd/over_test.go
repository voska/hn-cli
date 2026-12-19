package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/voska/hn-cli/internal/api"
)

func TestOver(t *testing.T) {
	requests := make(chan *http.Request, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r
		fmt.Fprint(w, `{"nbHits":1,"hits":[{"title":"Example","points":500}]}`)
	}))
	defer srv.Close()
	oldClient := hnClient
	oldFilters := over
	hnClient = api.NewClient(srv.URL, srv.Client())
	defer func() {
		hnClient = oldClient
		over = oldFilters
		rootCmd.SetArgs(nil)
	}()

	run := func(args ...string) *http.Request {
		t.Helper()
		rootCmd.SetArgs(args)
		if err := Execute(); err != nil {
			t.Fatal(err)
		}
		select {
		case req := <-requests:
			return req
		default:
			t.Fatalf("no request for %v", args)
			return nil
		}
	}

	start := time.Now().Unix()
	req := run("over", "200")
	end := time.Now().Unix()
	q := req.URL.Query()
	if req.URL.Path != "/search_by_date" || q.Get("tags") != "story" || q.Get("query") != "" {
		t.Fatalf("want stories ordered by date without a query, got %s", req.URL)
	}
	var after int64
	filters := q.Get("numericFilters")
	if _, err := fmt.Sscanf(filters, "created_at_i>%d,points>=200", &after); err != nil ||
		after < start-86400 || after > end-86400 {
		t.Fatalf("want 200+ points in the last 24 hours, got %q", filters)
	}

	req = run("o", "500", "-n", "7", "--after", "2026-03-01", "--before", "2026-04-01",
		"--by", "pg", "--tag", "show_hn", "--page", "2")
	q = req.URL.Query()
	if req.URL.Path != "/search_by_date" || q.Get("query") != "" || q.Get("hitsPerPage") != "7" ||
		q.Get("numericFilters") != "created_at_i>1772323200,created_at_i<1775001600,points>=500" ||
		q.Get("tags") != "story,show_hn,author_pg" || q.Get("page") != "2" {
		t.Errorf("unexpected filtered search: %s", req.URL)
	}
}

func TestOverInvalidPoints(t *testing.T) {
	defer rootCmd.SetArgs(nil)
	for _, points := range []string{
		"0", "-1", "1.5", "abc", "9999999999999999999999",
		"-1.5", "-0.5", "-9223372036854775808", "-1e999",
	} {
		for _, name := range []string{"over", "o"} {
			rootCmd.SetArgs([]string{name, points})
			if err := Execute(); err == nil || !strings.Contains(err.Error(), "positive integer") {
				t.Errorf("%s %q: want a positive integer error, got %v", name, points, err)
			}
		}
	}
}

func TestOverUnknownFlag(t *testing.T) {
	defer rootCmd.SetArgs(nil)
	rootCmd.SetArgs([]string{"over", "-x"})
	if err := Execute(); err == nil || !strings.Contains(err.Error(), "unknown shorthand flag") {
		t.Errorf("over -x: want an unknown flag error, got %v", err)
	}
}

func TestOverHelpWidth(t *testing.T) {
	for _, line := range strings.Split(overCmd.Long, "\n") {
		if len(line) > 40 {
			t.Errorf("help introduction exceeds 40 columns: %q", line)
		}
	}
}
