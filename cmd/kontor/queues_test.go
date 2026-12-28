package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"kontor/internal/model"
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
	secret, err := a.auth.NewToken("test", model.TokenReads, "")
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

// queuesOf finds every queue the program can reach, also one a service made
// for itself, so that a new one cannot be forgotten.
func queuesOf(a *app) map[string]*jobs.Queue {
	out := map[string]*jobs.Queue{}
	seen := map[uintptr]bool{}
	var walk func(string, reflect.Value)
	walk = func(path string, v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() || seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
			if v.Type() == reflect.TypeFor[*jobs.Queue]() {
				out[path] = (*jobs.Queue)(v.UnsafePointer())
				return
			}
			walk(path, v.Elem())
		case reflect.Interface:
			walk(path, v.Elem())
		case reflect.Struct:
			for i := range v.NumField() {
				walk(path+"."+v.Type().Field(i).Name, v.Field(i))
			}
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(path+"."+strconv.Itoa(i), v.Index(i))
			}
		case reflect.Map:
			for entry := v.MapRange(); entry.Next(); {
				walk(path+"."+fmt.Sprint(entry.Key()), entry.Value())
			}
		}
	}
	walk("app", reflect.ValueOf(a))
	return out
}
