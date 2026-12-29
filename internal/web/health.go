package web

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	healthsrv "kontor/internal/services/health"
)

const healthPage = "/gesundheit"

// A chart is drawn in its own units and stretched to the page.
const (
	trendWidth  = 300
	trendHeight = 100
)

type healthData struct {
	healthsrv.Report
	Digest  healthsrv.Preview
	Disks   []diskView
	Trashes []trashView
}

type diskView struct {
	healthsrv.Disk
	Trend trend
}

type trashView struct {
	healthsrv.Trash
	Bytes   int64
	Counted bool
	Trend   trend
}

// trend is a line of bytes over days; with fewer than two days there is none.
type trend struct {
	Width, Height int
	Points        string // of the line, "0.0,40.0 300.0,10.0"
	Labels        string // the days, split on "|"
	Values        string // the sizes, split on "|"
	Top, Half     string // of the value axis
	First, Last   string // the days at the ends
}

func (s *server) healthPage(w http.ResponseWriter, r *http.Request) {
	report, err := s.health.Report()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	preview, err := s.health.Preview()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	lang := i18n.Pick(r.Header.Get("Accept-Language"))
	data := healthData{Report: report, Digest: preview}
	for _, disk := range report.Disks {
		data.Disks = append(data.Disks, diskView{disk, trendOf(lang, disk.History)})
	}
	for _, trash := range report.Trashes {
		bytes, counted := trash.Size()
		data.Trashes = append(data.Trashes, trashView{trash, bytes, counted, trendOf(lang, trash.History)})
	}
	s.render(w, r, "gesundheit", "health.title", data)
}

// trendOf places each day by its date, so that a gap is as wide as it was.
func trendOf(lang i18n.Lang, days []model.HealthDay) trend {
	if len(days) < 2 {
		return trend{}
	}
	first, last := dateOf(days[0].Day), dateOf(days[len(days)-1].Day)
	span := math.Max(last.Sub(first).Hours(), 1)
	var top int64 = 1
	for _, d := range days {
		top = max(top, d.Value)
	}

	var points, labels, values []string
	for _, d := range days {
		x := dateOf(d.Day).Sub(first).Hours() / span * trendWidth
		y := trendHeight - float64(d.Value)/float64(top)*trendHeight
		points = append(points, strconv.FormatFloat(x, 'f', 1, 64)+","+strconv.FormatFloat(y, 'f', 1, 64))
		labels = append(labels, day(lang, d.Day))
		values = append(values, size(lang, d.Value))
	}
	return trend{Width: trendWidth, Height: trendHeight, Points: strings.Join(points, " "),
		Labels: strings.Join(labels, "|"), Values: strings.Join(values, "|"),
		Top: size(lang, top), Half: size(lang, top/2), First: labels[0], Last: labels[len(labels)-1]}
}

// dateOf reads a day the service wrote.
func dateOf(day string) time.Time {
	at, _ := time.Parse(model.DateFormat, day)
	return at
}
