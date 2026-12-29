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
	"sync"
	"sync/atomic"
	"testing"
	"time"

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

	// Only a served queue is told; a job that does not end keeps its own.
	ctx, stop := context.WithCancel(context.Background())
	served := sync.WaitGroup{}
	t.Cleanup(func() { stop(); served.Wait() })
	queues := queuesOf(a)
	for name, queue := range queues {
		job := jobs.Job{Kind: "test", Key: name, Run: func(ctx context.Context) error { <-ctx.Done(); return nil }}
		if err := queue.Add(job); err != nil {
			t.Fatal(err)
		}
		served.Go(func() { queue.Serve(ctx) })
		for !queue.Serving() {
			time.Sleep(time.Millisecond)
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

// serve serves every queue of the program; read-only, those that write are not
// served. A queue added and never started is found here.
func TestServeServesAllQueues(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		t.Run(fmt.Sprintf("read_only %v", readOnly), func(t *testing.T) {
			config(t, testkit.Folders(t), readOnly)
			settingsText(t, func(old string) string { return "listen: 127.0.0.1:0\n" + old })
			a := opened(t)
			queues := queuesOf(a)
			unserved := map[*jobs.Queue]bool{}
			if readOnly {
				for _, queue := range []*jobs.Queue{a.queue, a.runs, a.measures, a.joins, a.asks, a.fixes} {
					unserved[queue] = true
				}
			}

			ran := map[string]*atomic.Bool{}
			for name, queue := range queues {
				done := &atomic.Bool{}
				ran[name] = done
				if err := queue.Add(jobs.Job{Kind: "test", Key: name, Run: func(context.Context) error { done.Store(true); return nil }}); err != nil {
					t.Fatal(err)
				}
			}

			ctx, cancel := context.WithCancel(context.Background())
			stopped := served(ctx, a)
			defer func() {
				cancel()
				if err := <-stopped; err != nil {
					t.Error(err)
				}
			}()

			for name, queue := range queues {
				if !unserved[queue] {
					waitFor(t, "the job of "+name, ran[name].Load)
				}
			}
			time.Sleep(stillRuns)
			for name, queue := range queues {
				if unserved[queue] && (ran[name].Load() || queue.Serving()) {
					t.Errorf("%s is served while read-only", name)
				}
			}
		})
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
