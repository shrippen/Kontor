package repos_test

import (
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// What is kept whole has a limit per owner; what lies on the disk is kept as
// a small copy and its place only.
func TestOffersLimit(t *testing.T) {
	store := repos.NewOffers(testkit.Database(t))
	big := func(sum string, source model.PictureSource) model.Offer {
		return model.Offer{Sum: sum, Source: source, Picture: make([]byte, repos.MaxStored/5*2), Thumb: []byte("t")}
	}
	now := time.Now()
	if kept, err := store.Add("album:A", big("upload", model.SourceUpload), now); !kept || err != nil {
		t.Fatal(kept, err)
	}
	file := model.Offer{Sum: "file", Source: model.SourceFolder, Size: 7, Place: model.Place{Root: model.RootLibrary, Rel: "A/x:y.jpg"}, Thumb: []byte("t")}
	if err := store.Found("album:A", []model.Offer{file, big("one", model.SourceArchive), big("two", model.SourceArchive)}, nil, 1, now); err != nil {
		t.Fatal(err)
	}

	// The upload stays, one more has room beside it, the other is counted.
	look, err := store.Look("album:A")
	if err != nil || look.LeftOut != 2 {
		t.Errorf("left out %d, %v", look.LeftOut, err)
	}
	offers, err := store.List("album:A")
	if err != nil || len(offers) != 3 {
		t.Fatalf("%d offers, %v", len(offers), err)
	}
	got, err := store.Get("album:A", "file")
	if err != nil || got.Picture != nil || got.Place != file.Place || got.Size != 7 {
		t.Errorf("%+v, %v", got, err)
	}
	roomLeft(t, store, big("three", model.SourceUpload), now)
}

// roomLeft says that a full owner takes no more, while another does.
func roomLeft(t *testing.T, store *repos.Offers, more model.Offer, now time.Time) {
	t.Helper()
	if kept, err := store.Add("album:A", more, now); kept || err != nil {
		t.Errorf("over the limit: %t, %v", kept, err)
	}
	if kept, err := store.Add("album:B", more, now); !kept || err != nil {
		t.Errorf("another owner: %t, %v", kept, err)
	}
}

// A picture the owner uploads is his, also if a search had found it: the daily
// copy leaves out what was only found.
func TestOffersUploadFound(t *testing.T) {
	store, now := repos.NewOffers(testkit.Database(t)), time.Now()
	found := model.Offer{Sum: "one", Source: model.SourceArchive, Picture: []byte("p"), Thumb: []byte("t")}
	if err := store.Found("album:A", []model.Offer{found}, nil, 0, now); err != nil {
		t.Fatal(err)
	}
	uploaded := found
	uploaded.Source = model.SourceUpload
	if kept, err := store.Add("album:A", uploaded, now); !kept || err != nil {
		t.Fatal(kept, err)
	}
	if got, err := store.List("album:A"); err != nil || len(got) != 1 || got[0].Source != model.SourceUpload {
		t.Errorf("%+v, %v", got, err)
	}
}
