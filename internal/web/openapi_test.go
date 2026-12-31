package web

import (
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
)

type described struct {
	Paths      map[string]map[string]any `yaml:"paths"`
	Components struct {
		Schemas map[string]schema `yaml:"schemas"`
	} `yaml:"components"`
}

type schema struct {
	Ref        string            `yaml:"$ref"`
	Type       string            `yaml:"type"`
	Properties map[string]schema `yaml:"properties"`
	Items      *schema           `yaml:"items"`
	Enum       []string          `yaml:"enum"`
}

func description(t *testing.T) (out described) {
	t.Helper()
	if err := yaml.Unmarshal(apiDescription, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// Every route is described, and nothing else is.
func TestDescriptionHasRoutes(t *testing.T) {
	var served, told []string
	for _, route := range (&server{}).apiRoutes() {
		path := strings.TrimPrefix(strings.ReplaceAll(route.path, "...}", "}"), apiRoot)
		served = append(served, strings.ToLower(route.method)+" "+path)
	}
	for path, methods := range description(t).Paths {
		for method := range methods {
			told = append(told, method+" "+path)
		}
	}
	slices.Sort(served)
	slices.Sort(told)
	if !slices.Equal(served, told) {
		t.Errorf("served:\n%v\ndescribed:\n%v", served, told)
	}
}

// Every address may refuse: a wrong token, and after several the sender.
func TestDescriptionHasRefusals(t *testing.T) {
	for path, methods := range description(t).Paths {
		for method, told := range methods {
			operation, _ := told.(map[string]any)
			answers, _ := operation["responses"].(map[string]any)
			for _, status := range []int{http.StatusUnauthorized, http.StatusTooManyRequests} {
				if answers[strconv.Itoa(status)] == nil {
					t.Errorf("%s %s: no answer %d", method, path, status)
				}
			}
		}
	}
}

// The kinds of jobs and chores are fixed names, all of them described.
func TestDescriptionHasKinds(t *testing.T) {
	var kinds, chores []string
	for kind := range jobTexts {
		if kind != kindScan && kind != kindDownload {
			kinds = append(kinds, string(kind))
		}
	}
	for _, chore := range model.Chores {
		chores = append(chores, string(chore))
	}
	found := description(t).Components.Schemas
	var named []string
	if items := found["Jobs"].Properties["chores"].Items; items != nil {
		named = items.Enum
	}

	for name, told := range map[string][2][]string{
		"Job.kind":    {found["Job"].Properties["kind"].Enum, kinds},
		"Jobs.chores": {named, chores},
	} {
		got, want := slices.Sorted(slices.Values(told[0])), slices.Sorted(slices.Values(told[1]))
		if !slices.Equal(got, want) {
			t.Errorf("%s: described %v, answered %v", name, got, want)
		}
	}
}

// Every field of an answer is described with its kind, and nothing else is.
func TestDescriptionHasFields(t *testing.T) {
	list := func(item any) map[string]reflect.Type {
		fields := fieldsOfType(reflect.TypeFor[apiList]())
		fields["items"] = reflect.SliceOf(reflect.TypeOf(item))
		return fields
	}
	history := list(apiChange{})
	delete(history, "total")
	delete(history, "per_page")
	found := description(t).Components.Schemas
	answers := map[string]map[string]reflect.Type{
		"AlbumList": list(apiAlbum{}), "InboxList": list(apiFolder{}), "ChangeList": history, "NewsList": list(apiNewsItem{}),
		"BookList": list(apiBook{}), "ConcertList": concertList(), "SimilarList": list(apiSimilarArtist{}), "MissingList": list(apiMissingAlbum{}),
	}
	for name, v := range map[string]any{"Album": apiAlbum{}, "AlbumFull": apiAlbumFull{}, "Track": apiTrack{}, "Folder": apiFolder{},
		"Release": apiRelease{}, "Change": apiChange{}, "Run": apiRun{}, "Jobs": apiJobs{}, "Job": apiJob{}, "Scan": apiScan{},
		"Download": apiDownload{}, "News": apiNewsItem{},
		"Discover": apiDiscoverState{}, "Trouble": apiTrouble{}, "Watched": apiWatched{}, "Hidden": apiHidden{}, "Similar": apiSimilarArtist{}, "Missing": apiMissingAlbum{},
		"Preview": apiPreview{}, "Step": apiStep{}, "Tag": apiTag{}, "Book": apiBook{}, "BookFull": apiBookFull{}, "Series": apiSeries{}, "Chapter": apiChapter{},
		"Health": apiHealthReport{}, "HealthLibrary": apiLibrary{}, "Place": apiPlace{}, "Disk": apiDisk{}, "Unchecked": apiUnchecked{},
		"Concert": apiConcert{}, "ConcertLink": apiConcertLink{}, "Trash": apiTrash{}, "Service": apiService{}, "Copies": apiCopies{}} {
		answers[name] = fieldsOfType(reflect.TypeOf(v))
	}

	for name, fields := range answers {
		properties := found[name].Properties
		if got, want := slices.Sorted(maps.Keys(properties)), slices.Sorted(maps.Keys(fields)); !slices.Equal(got, want) {
			t.Errorf("%s: described %v, answered %v", name, got, want)
			continue
		}
		for field, kind := range fields {
			if p := properties[field]; p.Ref == "" && p.Type != jsonType(kind) {
				t.Errorf("%s.%s: described %q, answered %q", name, field, p.Type, jsonType(kind))
			}
		}
	}
}

// concertList is a list that also tells how the search stands.
func concertList() map[string]reflect.Type {
	fields := fieldsOfType(reflect.TypeFor[apiConcerts]())
	fields["items"] = reflect.TypeFor[[]apiConcert]()
	return fields
}

// fieldsOfType are the fields of an answer by their names in JSON.
func fieldsOfType(of reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for _, field := range reflect.VisibleFields(of) {
		if field.Anonymous { // its fields follow
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		out[name] = field.Type
	}
	return out
}

func jsonType(of reflect.Type) string {
	if of.String() == "time.Time" {
		return "string"
	}
	switch of.Kind() {
	case reflect.Pointer:
		return jsonType(of.Elem())
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int64:
		return "integer"
	case reflect.Slice:
		return "array"
	}
	return "object"
}
