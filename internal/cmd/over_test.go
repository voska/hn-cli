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
		fmt.Fprint(w, `{"hits":[{"title":"Example","points":200}]}`)
	}))
	defer srv.Close()
	oldClient := hnClient
	hnClient = api.NewClient(srv.URL, srv.Client())
	defer func() {
		hnClient = oldClient
		rootCmd.SetArgs(nil)
	}()

	start := time.Now().Unix()
	rootCmd.SetArgs([]string{"over", "200"})
	if err := Execute(); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Unix()
	req := <-requests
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

	rootCmd.SetArgs([]string{"o", "500", "-n", "7", "--after", "2026-03-01", "--before", "2026-04-01", "--by", "pg", "--tag", "show_hn", "--page", "2"})
	if err := Execute(); err != nil {
		t.Fatal(err)
	}
	req = <-requests
	q = req.URL.Query()
	if req.URL.Path != "/search_by_date" || q.Get("query") != "" || q.Get("hitsPerPage") != "7" ||
		q.Get("numericFilters") != "created_at_i>1772323200,created_at_i<1775001600,points>=500" ||
		q.Get("tags") != "story,show_hn,author_pg" || q.Get("page") != "2" {
		t.Errorf("unexpected filtered search: %s", req.URL)
	}
}

func TestOverInvalidPoints(t *testing.T) {
	defer rootCmd.SetArgs(nil)
	for _, points := range []string{"0", "-1", "1.5", "abc", "9999999999999999999999"} {
		rootCmd.SetArgs([]string{"over", points})
		if err := Execute(); err == nil || !strings.Contains(err.Error(), "positive integer") {
			t.Errorf("over %q: want a positive integer error, got %v", points, err)
		}
	}
}
