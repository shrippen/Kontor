package audible

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

// weather is made up, in the form Audible answers for a series: its books,
// and an entry of a list of the shop.
const weather = `{"product":{"asin":"S000000001","content_delivery_type":"BookSeries","relationships":[
{"asin":"B000000001","relationship_to_product":"child","relationship_type":"series","sequence":"1","sort":"1"},
{"asin":"B000000002","relationship_to_product":"child","relationship_type":"series","sequence":"2.5","sort":"2"},
{"asin":"B000000003","relationship_to_product":"child","relationship_type":"series","sequence":"","sort":"3"},
{"asin":"B000000009","relationship_to_product":"child","relationship_type":"merchant_title_authority","sequence":"9"},
{"asin":"B000000004","relationship_to_product":"parent","relationship_type":"series","sequence":"4"}]}}`

// The third book is one the shop does not know.
const weatherBooks = `{"products":[
{"asin":"B000000001","title":"Fog ","language":"german","release_date":"2021-05-24","format_type":"unabridged","series":[{"asin":"S000000001","title":"Weather","sequence":"1"}]},
{"asin":"B000000002","title":"Rain","language":"german","release_date":"2200-01-01","format_type":"abridged"},
{"asin":"B000000003","asset_details":[]}],"total_results":3}`

func TestVolumes(t *testing.T) {
	var asked []string
	c := New(&http.Client{Transport: answers(func(req *http.Request) (int, string) {
		asked = append(asked, req.URL.String())
		if strings.HasSuffix(req.URL.Path, "/S000000001") {
			return http.StatusOK, weather
		}
		return http.StatusOK, weatherBooks
	})})
	got, err := c.Volumes(context.Background(), "S000000001", "de")
	want := []model.ShopVolume{
		{ASIN: "B000000001", Title: "Fog", Part: "1", Language: "german", Date: "2021-05-24", URL: "https://www.audible.de/pd/B000000001"},
		{ASIN: "B000000002", Title: "Rain", Part: "2.5", Language: "german", Abridged: true, URL: "https://www.audible.de/pd/B000000002"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}
	wantAsked := []string{
		"https://api.audible.de/1.0/catalog/products/S000000001?response_groups=relationships",
		"https://api.audible.de/1.0/catalog/products?asins=B000000001%2CB000000002%2CB000000003&num_results=50&response_groups=media%2Cproduct_attrs%2Cseries",
	}
	if !reflect.DeepEqual(asked, wantAsked) {
		t.Error(asked)
	}
}

// Audible takes 50 ASINs in a request.
func TestLongSeries(t *testing.T) {
	var many []string
	for i := range 120 {
		many = append(many, fmt.Sprintf(`{"asin":"B%09d","relationship_to_product":"child","relationship_type":"series","sequence":"%d"}`, i, i+1))
	}
	var sizes []int
	c := New(&http.Client{Transport: answers(func(req *http.Request) (int, string) {
		ids := req.URL.Query().Get("asins")
		if ids == "" {
			return http.StatusOK, `{"product":{"relationships":[` + strings.Join(many, ",") + `]}}`
		}
		var out []string
		for id := range strings.SplitSeq(ids, ",") {
			out = append(out, `{"asin":"`+id+`","title":"T"}`)
		}
		sizes = append(sizes, len(out))
		return http.StatusOK, `{"products":[` + strings.Join(out, ",") + `]}`
	})})
	c.service.Pace(rate.NewLimiter(rate.Inf, 1))
	got, err := c.Volumes(context.Background(), "S000000001", "de")
	if err != nil || len(got) != 120 || got[119].Part != "120" || !slices.Equal(sizes, []int{50, 50, 20}) {
		t.Errorf("%d %v %v", len(got), sizes, err)
	}
}

func TestBooksOfShelf(t *testing.T) {
	c := New(&http.Client{Transport: answers(func(*http.Request) (int, string) { return http.StatusOK, weatherBooks })})
	got, err := c.Books(context.Background(), []string{"B000000001", "B000000003"}, "de")
	want := []model.ShopBook{
		{ASIN: "B000000001", Language: "german", Series: []model.ShopSeries{{ASIN: "S000000001", Name: "Weather", Part: "1"}}},
		{ASIN: "B000000002", Language: "german"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}
}

// The books of a long series on the shelf go in as many requests as needed.
func TestManyBooksOfShelf(t *testing.T) {
	var sizes []int
	c := New(&http.Client{Transport: answers(func(req *http.Request) (int, string) {
		var out []string
		for id := range strings.SplitSeq(req.URL.Query().Get("asins"), ",") {
			out = append(out, `{"asin":"`+id+`","title":"T"}`)
		}
		sizes = append(sizes, len(out))
		return http.StatusOK, `{"products":[` + strings.Join(out, ",") + `]}`
	})})
	c.service.Pace(rate.NewLimiter(rate.Inf, 1))
	var asked []string
	for i := range 120 {
		asked = append(asked, fmt.Sprintf("B%09d", i))
	}
	got, err := c.Books(context.Background(), asked, "de")
	if err != nil || len(got) != 120 || !slices.Equal(sizes, []int{50, 50, 20}) {
		t.Errorf("%d %v %v", len(got), sizes, err)
	}
}

func TestSeriesFails(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   error
	}{
		{http.StatusOK, `{"product":{"asin":"S000000001"}}`, ErrNoSeries},
		{http.StatusOK, `{}`, ErrAnswer},
		{http.StatusOK, `<html>`, ErrAnswer},
		{http.StatusTooManyRequests, ``, model.ErrTooMany},
	} {
		client := New(&http.Client{Transport: answers(func(*http.Request) (int, string) { return c.status, c.body })})
		if _, err := client.Volumes(context.Background(), "S000000001", "de"); !errors.Is(err, c.want) || !strings.HasPrefix(err.Error(), "audible series: ") {
			t.Errorf("%d %s: %v", c.status, c.body, err)
		}
	}
}
