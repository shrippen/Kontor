package web

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"html"
	"html/template"
	"log/slog"
	"maps"
	"math"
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

// narrowShare is the share of a board, in percent, below which a spine has the
// width of its floor in Kante: 0.5 % is 5 px on a desk.
const narrowShare = 0.5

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
	Doubt         watch.Doubt
	Verdict       verdict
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
	music, err := s.Library.Gaps()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	state, err := s.verdict(music)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	cards, err := s.Library.Cards()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	tint := r.URL.Query().Get("farbe")
	if _, ok := tints[tint]; !ok {
		tint = "cover"
	}
	latest, novels, err := s.Books.Latest(recentCount)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Only the news tile hangs on it: the page opens without what it says.
	doubt, err := s.Artists.Doubt()
	if err != nil {
		slog.Error("start page without the doubts about the news", "err", err)
		doubt = watch.Doubt{Unread: true}
	}
	data := shelfData{Verdict: state, Doubt: doubt, Albums: len(cards), Books: novels, Tint: tint, Boards: boards(cards, tint), Recent: lately(cards, latest)}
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
			writeSpine(&spines, c, tint, float64(c.Tracks+spineGap)/float64(widest)*100)
		}
		out = append(out, board{Decade: d, Count: len(byDecade[d]), Spines: template.HTML(spines.String())})
	}
	return out
}

// writeSpine writes one album of a board, as short as it can be: there are
// thousands. A narrow one names no width, and one without a colour none.
//
//	<a href="/album/Ann/Sea" tabindex="-1" title="Ann – Sea" style="--c:#a0522d;--w:1.234%;--h:0.83"></a>
func writeSpine(out *strings.Builder, c model.Card, tint string, share float64) {
	fmt.Fprintf(out, `<a href="%s" tabindex="-1" title="%s" style="`,
		html.EscapeString(albumPath(c.Folder)), html.EscapeString(c.Artist+" – "+c.Title))
	if colour := spineColor(c, tint); colour != noCover {
		fmt.Fprintf(out, "--c:%s;", html.EscapeString(colour))
	}
	// Cut, not rounded: a full board must not add up to more than itself and wrap.
	if share >= narrowShare {
		fmt.Fprintf(out, "--w:%.3f%%;", math.Floor(share*1000)/1000)
	}
	fmt.Fprintf(out, `--h:%.2f"></a>`, float64(spineHeight(c.Folder))/100)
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
	Cards     []pickedCard
	Pick      wallPick
	Decades   []facet
	Qualities []facet
	Words     []facet
	Genres    []facet // the most frequent
	Rare      []facet // the other genres
	Set       int     // how many filters are set
	More      string  // link to the next page, or ""
	Back      string
}

func (s *server) wall(w http.ResponseWriter, r *http.Request) {
	cards, err := s.Library.Cards()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	picked, err := s.pickedSet()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	params := r.URL.Query()
	q := wallQuery(params)
	list := found(cards, params, picked)
	shown, part := cutList(list, pageSize, pageAddress(params, pageField, ""))
	data := wallData{Query: q, List: params.Get(lookParam) == "liste", Looks: looks(params, "wall.covers", "wall.list", "liste"), Found: len(list), Cards: marked(shown, picked), Pick: wallPickOf(params, picked), Back: part.Back, More: part.More}
	data.Pick.Loud, data.Pick.Move = s.AlbumCare.CanLoud(), s.AlbumCare.CanRun()
	data.Pick.Unseen = len(picked) - pickedAmong(shown, picked)
	data.Pick.Found = pickedAmong(list, picked)
	data.count(library.Count(viewed(cards, params, picked), q), params)
	for _, set := range []bool{q.Decade != 0, q.Quality != "", q.Words != "", q.Genre != "", data.Pick.Only} {
		if set {
			data.Set++
		}
	}
	s.render(w, r, "bibliothek", "nav.library", data)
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

// genreParam in the address is the genre the wall shows.
const genreParam = "genre"

// commonGenres is how many genres show before the list folds.
const commonGenres = 8

// count fills the filters: albums per decade, quality, reach of lyrics and
// genre, among those the search and the other filters leave.
func (d *wallData) count(tally library.FilterCounts, params url.Values) {
	for _, decade := range slices.Backward(slices.Sorted(maps.Keys(tally.Decades))) {
		d.Decades = append(d.Decades, toggle(params, "jahrzehnt", strconv.Itoa(decade), tally.Decades[decade]))
	}
	for _, key := range legendOrder["quality"] {
		d.Qualities = append(d.Qualities, toggle(params, "qualitaet", key, tally.Qualities[model.Quality(key)]))
	}
	for _, key := range legendOrder["words"] {
		d.Words = append(d.Words, toggle(params, "texte", key, tally.Words[model.Words(key)]))
	}
	d.Genres, d.Rare = genreFacets(tally.Genres, params, d.Query.Genre)
}

// genreFacets are the most frequent genres and the rest; the one set is always
// among the first, also without albums.
func genreFacets(tally []library.Tally, params url.Values, set string) (common, rare []facet) {
	isSet := func(t library.Tally) bool { return set != "" && strings.EqualFold(t.Name, set) }
	if set != "" && !slices.ContainsFunc(tally, isSet) {
		tally = append(slices.Clone(tally), library.Tally{Name: set})
	}
	for i, t := range tally {
		one := toggle(params, genreParam, t.Name, t.Count)
		if isSet(t) {
			one.On, one.Link = true, with(without(params, pageField), genreParam, "")
		}
		if i < commonGenres || one.On {
			common = append(common, one)
			continue
		}
		rare = append(rare, one)
	}
	return common, rare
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
