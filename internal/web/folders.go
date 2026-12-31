package web

import (
	"cmp"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/library"
)

// foldersPath is the page of the library's folders as the last scan found
// them (S-04). It only shows.
const foldersPath = "/wartung/ordner"

// What the page lists in place of a folder, with ?zeige=.
const (
	showForeign = "fremde"
	showEmpty   = "leere"
)

// kind is an ending of foreign files, e.g. ".dsf", with how many have it.
type kind struct {
	Ext   string // "" for files without one
	Count int
}

type crumb struct{ Name, Folder string }

type foldersData struct {
	library.Tree
	Odd     []model.Branch // of Branches: those that stand out, on this page
	Plain   []model.Branch // and the others
	Odds    int            // how many stand out in all
	Plains  int
	Crumbs  []crumb // from the library down
	Show    string  // showForeign, showEmpty or ""
	Strange int     // foreign files in the library
	Bare    int     // empty folders in the library

	Kinds       []kind // of the foreign files, the most first
	Kind        string // the ending picked with ?art=, or ""
	StrangeList []model.AlbumFile
	EmptyList   []string
	Listed      cut  // the page of the branches or of either list
	Known       bool // all files and folders are known: a list may say it has none
}

func (s *server) foldersPage(w http.ResponseWriter, r *http.Request) {
	// Asked first: a scan that ends meanwhile must not vouch for older lists.
	gaps, err := s.Library.Gaps()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	tree, err := s.Library.Tree(r.PathValue("folder"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	foreign, empty, err := s.Library.Odd()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	data := foldersData{Known: gaps.NamesKnown(), Tree: tree, Strange: len(foreign), Bare: len(empty), Show: r.URL.Query().Get("zeige")}
	switch data.Show {
	case showForeign:
		data.Kinds, data.Kind = kinds(foreign), r.URL.Query().Get("art")
		if data.Kind != "" {
			foreign = slices.DeleteFunc(foreign, func(f model.AlbumFile) bool { return ending(f) != data.Kind })
		}
		data.StrangeList, data.Listed = cutList(foreign, upkeepRows, pageAddress(r.URL.Query(), pageField, ""))
	case showEmpty:
		data.EmptyList, data.Listed = cutList(empty, upkeepRows, pageAddress(r.URL.Query(), pageField, ""))
	default:
		data.Show, data.Crumbs = "", crumbs(tree.Folder)
		data.sort(pageAddress(r.URL.Query(), pageField, ""))
	}
	s.render(w, r, "ordner", "folders.title", data)
}

// sort puts what stands out first, else it would be lost in a long list, and
// cuts out the page of the branches asked for.
func (d *foldersData) sort(at address) {
	odd := func(b model.Branch) bool { return b.Empty || b.Foreign > 0 || b.Unread }
	first := slices.DeleteFunc(slices.Clone(d.Branches), func(b model.Branch) bool { return !odd(b) })
	d.Odds, d.Plains = len(first), len(d.Branches)-len(first)

	var shown []model.Branch
	shown, d.Listed = cutList(append(first, slices.DeleteFunc(slices.Clone(d.Branches), odd)...), upkeepRows, at)
	split := min(max(d.Odds-(d.Listed.From-1), 0), len(shown))
	d.Odd, d.Plain = shown[:split], shown[split:]

	files := d.Files
	strange := func(f model.AlbumFile) bool { return d.Foreign[f.Name] }
	d.Files = append(slices.DeleteFunc(slices.Clone(files), func(f model.AlbumFile) bool { return !strange(f) }),
		slices.DeleteFunc(slices.Clone(files), strange)...)
}

func ending(f model.AlbumFile) string { return strings.ToLower(filepath.Ext(f.Name)) }

func kinds(files []model.AlbumFile) []kind {
	counts := map[string]int{}
	for _, f := range files {
		counts[ending(f)]++
	}
	out := make([]kind, 0, len(counts))
	for ext, n := range counts {
		out = append(out, kind{Ext: ext, Count: n})
	}
	slices.SortFunc(out, func(a, b kind) int { return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Ext, b.Ext)) })
	return out
}

// crumbs are the folders on the way to one: "Ann/Fog" gives Ann and Ann/Fog.
func crumbs(folder string) []crumb {
	if folder == "." {
		return nil
	}
	parts := strings.Split(folder, "/")
	out := make([]crumb, len(parts))
	for i, name := range parts {
		out[i] = crumb{Name: name, Folder: strings.Join(parts[:i+1], "/")}
	}
	return out
}

// size writes a number of bytes as "12,3 MB", in steps of 1000.
func size(lang i18n.Lang, n int64) string {
	const step = 1000
	if n < step {
		return number(lang, int(n)) + " B"
	}
	tenths, unit := n*10/step, 0
	for tenths >= step*10 && unit < len(units)-1 {
		tenths /= step
		unit++
	}
	point := "."
	if lang == i18n.German {
		point = ","
	}
	return number(lang, int(tenths/10)) + point + string(rune('0'+tenths%10)) + " " + units[unit]
}

var units = []string{"kB", "MB", "GB"}
