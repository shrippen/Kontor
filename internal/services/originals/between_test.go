package originals

import (
	"context"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// A job of the originals that ends while their page is read still shows there:
// the page read the originals of before its end.
func TestOriginalsEndWhileRead(t *testing.T) {
	for _, one := range []struct {
		name  string
		kind  jobs.Kind
		key   string
		shown func(Review) bool
	}{
		{"check", askCheck, "", func(r Review) bool { return r.Checking.Running }},
		{"read", askRead, "", func(r Review) bool { return r.Reading }},
		{"move", askRetire, "Fog", func(r Review) bool { return r.Moving["Fog"] }},
	} {
		t.Run(one.name, func(t *testing.T) {
			folders, d := testkit.Folders(t), testkit.Database(t)
			folders[model.RootBackup] = t.TempDir()
			s := siteOf(libraryOn(d, novels, folders))
			s.UseOriginals(repos.NewOriginals(d), folders)
			must(t, s.backup.store.Put(model.Original{Name: "Fog"}))
			// As read already: the page orders no read of its own.
			seen, err := s.backup.changed()
			must(t, err)
			s.backup.last.Store(&seen)

			queue := jobs.New()
			s.UseDecoder(nil, queue)
			s.useInbox(books.Inbox{Fixes: queue})
			ctx, stop := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { queue.Serve(ctx); close(done) }()
			t.Cleanup(func() { stop(); <-done })

			free := make(chan struct{})
			must(t, queue.Add(jobs.Job{Kind: one.kind, Key: one.key, Run: func(context.Context) error { <-free; return nil }}))

			// It ends right after the page has read the originals.
			s.backup.store = repos.NewOriginals(testkit.Between(t, d, "FROM originals o", func() {
				close(free)
				for end := time.Now().Add(time.Minute); queue.Busy(one.kind, one.key); time.Sleep(time.Millisecond) {
					if time.Now().After(end) {
						t.Error("it does not end")
						return
					}
				}
			}))

			page, err := s.Review()
			must(t, err)
			if !one.shown(page) {
				t.Errorf("the job does not show: %+v", page)
			}
		})
	}
}
