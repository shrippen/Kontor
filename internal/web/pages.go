package web

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"html"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/library"
	"kontor/internal/services/watch"
)

// recentCount is how many albums and books "lately added" shows.
const recentCount = 8

// pageSize is how many covers the wall shows at once.
const pageSize = 96

// spineGap is added to each album's tracks, so a single is still a spine.
const spineGap = 6

// Tints colour the spines of the shelf; "cover" takes each cover's colour.
var tints = map[string]map[string]string{
	"quality": {string(model.QualityHiRes): "var(--cyan)", string(model.QualityLossless): "var(--aqua)",
		string(model.QualityLossy): "var(--orange)", string(model.QualityMixed): "var(--purple)"},
	"words": {string(model.WordsSynced): "var(--aqua)", string(model.WordsText): "var(--cyan)",
		string(model.WordsInstrumental): "var(--fg3)", string(model.WordsPartial): "var(--yellow)", string(model.WordsMissing): "var(--orange)"},
}

// legendOrder keeps the legend in a meaningful order, best first.
var legendOrder = map[string][]string{
	"quality": {string(model.QualityHiRes), string(model.QualityLossless), string(model.QualityMixed), string(model.QualityLossy)},
	"words":   {string(model.WordsSynced), string(model.WordsText), string(model.WordsInstrumental), string(model.WordsPartial), string(model.WordsMissing)},
}

// noCover colours a spine whose album has no cover.
const noCover = "var(--bg2)"

type board struct {
	Decade int
	Count  int
	Spines template.HTML // one link per album; written here, as a template took 80 ms for all
}

type swatch struct{ Key, Color string }

type shelfData struct {
	Albums, Books int
	Tint          string
	Boards        []board
	Legend        []swatch
	Recent        []recent
	Why           reason // why the maintenance may not know all
	Doubt         watch.Doubt
}

// recent is an album or a book that came in lately.
type recent struct {
	Title, By   string
	Link, Cover string // addresses of its page and its small cover
	Color       string // of the cover; "" without one
	Added       time.Time
}

func (s *server) shelf(w http.ResponseWriter, r *http.Request) {
	// Asked first, as on the maintenance page: a scan that ends meanwhile must
	// not vouch for older numbers.
	music, err := s.library.Gaps()
	if err != nil {
		s.fail(w, err)
		return
	}
	why, err := s.why(music)
	if err != nil {
		s.fail(w, err)
		return
	}

	cards, err := s.library.Cards()
	if err != nil {
		s.fail(w, err)
		return
	}

	tint := r.URL.Query().Get("farbe")
	if _, ok := tints[tint]; !ok {
		tint = "cover"
	}
	latest, novels, err := s.books.Latest(recentCount)
	if err != nil {
		s.fail(w, err)
		return
	}
	// Only the news tile hangs on it: the page opens without what it says.
	doubt, err := s.artists.Doubt()
	if err != nil {
		slog.Error("start page without the doubts about the news", "err", err)
		doubt = watch.Doubt{Unread: true}
	}
	data := shelfData{Why: why, Doubt: doubt, Albums: len(cards), Books: novels, Tint: tint, Boards: boards(cards, tint), Recent: lately(cards, latest)}
	for _, key := range legendOrder[tint] {
		data.Legend = append(data.Legend, swatch{Key: key, Color: tints[tint][key]})
	}
	s.render(w, r, "regal", "nav.shelf", data)
}

// lately mixes the albums and books that came in last, the newest first. What
// has no date, as it lay in the library before Kontor, is not among them.
func lately(cards []model.Card, latest []books.Arrived) []recent {
	var out []recent
	for _, b := range latest {
		out = append(out, recent{Title: cmp.Or(b.Title, path.Base(b.Folder)), By: strings.Join(b.Authors, ", "), Link: bookPath(b.Library, b.Folder),
			Cover: thumbPath(b.Library, b.Folder), Color: b.Color, Added: b.Added})
	}
	for i, c := range library.Find(cards, library.Query{Order: library.ByAdded}) {
		if i == recentCount || c.Added.IsZero() {
			break
		}
		out = append(out, recent{Title: cmp.Or(c.Title, path.Base(c.Folder)), By: c.Artist, Link: albumPath(c.Folder), Cover: coverPath(c.Folder), Color: c.Color, Added: c.Added})
	}

	slices.SortStableFunc(out, func(a, b recent) int { return b.Added.Compare(a.Added) })
	return out[:min(recentCount, len(out))]
}

// boards puts the albums on one board per decade, oldest first; albums
// without a year go last.
func boards(cards []model.Card, tint string) []board {
	byDecade := map[int][]model.Card{}
	for _, c := range library.Find(cards, library.Query{Order: library.ByYear}) {
		d := library.Decade(c.Year)
		byDecade[d] = append(byDecade[d], c)
	}

	sums, widest := map[int]int{}, 1
	for d, cs := range byDecade {
		for _, c := range cs {
			sums[d] += c.Tracks + spineGap
		}
		widest = max(widest, sums[d])
	}

	decades := slices.Sorted(func(yield func(int) bool) {
		for d := range byDecade {
			if !yield(d) {
				return
			}
		}
	})
	if len(decades) > 0 && decades[0] == library.NoYear {
		decades = append(decades[1:], library.NoYear)
	}

	var out []board
	for _, d := range decades {
		var spines strings.Builder
		for _, c := range byDecade[d] {
			width := float64(c.Tracks+spineGap) / float64(widest) * 100
			fmt.Fprintf(&spines, `<a href="%s" tabindex="-1" title="%s" style="--c:%s;--w:%.3f%%;--h:%d%%"></a>`,
				html.EscapeString(albumPath(c.Folder)), html.EscapeString(c.Artist+" – "+c.Title),
				html.EscapeString(spineColor(c, tint)), width, spineHeight(c.Folder))
		}
		out = append(out, board{Decade: d, Count: len(byDecade[d]), Spines: template.HTML(spines.String())})
	}
	return out
}

func spineColor(c model.Card, tint string) string {
	switch tint {
	case "quality":
		return tints[tint][string(c.Quality)]
	case "words":
		return tints[tint][string(c.Words)]
	}
	if c.Color == "" {
		return noCover
	}
	return c.Color
}

// spineHeight gives every album its own height, the same on every visit:
// 72 to 100 % from its folder's name.
func spineHeight(folder string) int {
	h := fnv.New32a()
	h.Write([]byte(folder))
	return 72 + int(h.Sum32()%29)
}

// facet is a value to filter by, with how many albums have it.
type facet struct {
	Value string
	Count int
	On    bool
	Link  string
}

type wallData struct {
	Query     library.Query
	List      bool
	Looks     []look
	Found     int
	Cards     []model.Card
	Decades   []facet
	Qualities []facet
	Words     []facet
	Set       int    // how many filters are set
	More      string // link to the next page, or ""
	Back      string
}

func (s *server) wall(w http.ResponseWriter, r *http.Request) {
	cards, err := s.library.Cards()
	if err != nil {
		s.fail(w, err)
		return
	}

	params := r.URL.Query()
	decade, _ := strconv.Atoi(params.Get("jahrzehnt"))
	q := library.Query{Text: params.Get("q"), Decade: decade, Quality: model.Quality(params.Get("qualitaet")),
		Words: model.Words(params.Get("texte")), Order: library.Order(params.Get("sortierung"))}
	found := library.Find(cards, q)
	from, to, back, more := pageOf(params, len(found))
	data := wallData{Query: q, List: params.Get(lookParam) == "liste", Looks: looks(params, "wall.covers", "wall.list", "liste"), Found: len(found), Cards: found[from:to], Back: back, More: more}
	data.Decades, data.Qualities, data.Words = facets(cards, params)
	for _, set := range []bool{q.Decade != 0, q.Quality != "", q.Words != ""} {
		if set {
			data.Set++
		}
	}
	s.render(w, r, "bibliothek", "nav.library", data)
}

// pageOf picks pageSize of count, by ?seite=, and links the pages beside it.
func pageOf(params url.Values, count int) (from, to int, back, more string) {
	page, back, more := turn(params, pageField, (count+pageSize-1)/pageSize)
	return page * pageSize, min((page+1)*pageSize, count), back, more
}

// turn picks one of pages by a field of the address, and links those beside it.
func turn(params url.Values, field string, pages int) (page int, back, more string) {
	page, _ = strconv.Atoi(params.Get(field))
	page = max(min(page, pages-1), 0) // a made-up big page would overflow
	if page > 0 {
		back = with(params, field, strconv.Itoa(page-1))
	}
	if page+1 < pages {
		more = with(params, field, strconv.Itoa(page+1))
	}
	return page, back, more
}

// lookParam in the address picks how a list is shown.
const lookParam = "ansicht"

// look is one way to show a list.
type look struct {
	Text, Link string
	On         bool
}

// looks offers the usual way and another, value in the address.
func looks(params url.Values, usual, other, value string) []look {
	on := params.Get(lookParam) == value
	first := without(params, "seite")
	return []look{{usual, with(first, lookParam, ""), !on}, {other, with(first, lookParam, value), on}}
}

// facets counts the albums per decade, quality and reach of lyrics.
func facets(cards []model.Card, params url.Values) (decades, qualities, words []facet) {
	byDecade, byQuality, byWords := map[int]int{}, map[string]int{}, map[string]int{}
	for _, c := range cards {
		byDecade[library.Decade(c.Year)]++
		byQuality[string(c.Quality)]++
		byWords[string(c.Words)]++
	}

	for _, d := range slices.Backward(slices.Sorted(func(yield func(int) bool) {
		for d := range byDecade {
			if !yield(d) {
				return
			}
		}
	})) {
		decades = append(decades, toggle(params, "jahrzehnt", strconv.Itoa(d), byDecade[d]))
	}
	for _, key := range legendOrder["quality"] {
		qualities = append(qualities, toggle(params, "qualitaet", key, byQuality[key]))
	}
	for _, key := range legendOrder["words"] {
		words = append(words, toggle(params, "texte", key, byWords[key]))
	}
	return decades, qualities, words
}

// toggle makes a facet whose link sets the value, or takes it away if set.
func toggle(params url.Values, key, value string, count int) facet {
	on := params.Get(key) == value
	next := value
	if on {
		next = ""
	}
	f := facet{Value: value, Count: count, On: on, Link: with(without(params, "seite"), key, next)}
	return f
}

func with(params url.Values, key, value string) string {
	out := url.Values{}
	for k, v := range params {
		out[k] = slices.Clone(v)
	}
	if value == "" {
		out.Del(key)
	} else {
		out.Set(key, value)
	}
	return "?" + out.Encode()
}

func without(params url.Values, key string) url.Values {
	out := url.Values{}
	for k, v := range params {
		if k != key {
			out[k] = v
		}
	}
	return out
}
