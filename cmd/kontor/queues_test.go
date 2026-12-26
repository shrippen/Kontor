package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// Whatever queue a job waits in, the API names it (A-13).
func TestAPIListsAllQueues(t *testing.T) {
	config(t, testkit.Folders(t), false)
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	secret, err := a.auth.NewToken("test")
	if err != nil {
		t.Fatal(err)
	}

	queues := queuesOf(a)
	for name, queue := range queues { // nothing serves them: all wait
		if err := queue.Add(jobs.Job{Kind: "test", Key: name, Run: func(context.Context) error { return nil }}); err != nil {
			t.Fatal(err)
		}
	}

	pulse := repos.NewPulse(a.db)
	defer pulse.Close()
	server := httptest.NewServer(a.pages(pulse))
	defer server.Close()
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/jobs", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("%d %v", res.StatusCode, err)
	}
	for name := range queues {
		if !strings.Contains(string(body), `"`+name+`"`) {
			t.Errorf("the queue %q is not listed: %s", name, body)
		}
	}
}

// queuesOf finds every queue the program has by its field, so that a new one
// cannot be forgotten.
func queuesOf(a *app) map[string]*jobs.Queue {
	out := map[string]*jobs.Queue{}
	var walk func(reflect.Value)
	walk = func(fields reflect.Value) {
		for i := range fields.NumField() {
			field, about := fields.Field(i), fields.Type().Field(i)
			if about.Anonymous {
				walk(field)
				continue
			}
			if field.Type() == reflect.TypeFor[*jobs.Queue]() {
				out[about.Name] = (*jobs.Queue)(field.UnsafePointer())
			}
		}
	}
	walk(reflect.ValueOf(a).Elem())
	return out
}
