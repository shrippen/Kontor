package checks

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	earthKm = 6371.0
	// sameSpotKm is how far apart two venues of one concert may be placed.
	sameSpotKm = 1.0
)

// Circle is where the owner goes to concerts.
type Circle struct {
	Home     model.Point
	RadiusKm float64
}

// ConcertLink leads to what a source says of a concert.
type ConcertLink struct {
	Source model.OutsideService
	URL    string
}

// Near is a concert within the circle, of all sources that know it.
type Near struct {
	model.Concert
	Links    []ConcertLink // of the concert taken first
	Distance float64       // km
}

// Concerts puts together what the sources know of one concert and returns those
// from today within the circle by date, and how many could not be placed.
//
//	one artist, one day, and the same venue name or at most 1 km apart = one
func Concerts(found []model.Concert, where Circle, today string) (near []Near, unplaced int) {
	coming := slices.DeleteFunc(slices.Clone(found), func(c model.Concert) bool { return c.Date < today })
	// The best told first: it names the concert.
	slices.SortStableFunc(coming, func(a, b model.Concert) int {
		return cmp.Or(cmp.Compare(detail(b), detail(a)), strings.Compare(string(a.Source), string(b.Source)), strings.Compare(a.ID, b.ID))
	})

	var all [][]model.Concert
	byDay := map[[2]string][]int{}
	for _, c := range coming {
		day := [2]string{c.Artist, c.Date}
		i := slices.IndexFunc(byDay[day], func(i int) bool {
			return slices.ContainsFunc(all[i], func(o model.Concert) bool { return sameSpot(c.Venue, o.Venue) })
		})
		if i >= 0 {
			all[byDay[day][i]] = append(all[byDay[day][i]], c)
			continue
		}
		byDay[day] = append(byDay[day], len(all))
		all = append(all, []model.Concert{c})
	}

	for _, one := range all {
		merged := merge(one)
		if merged.Venue.At == nil {
			unplaced++
			continue
		}
		merged.Distance = distanceKm(where.Home, *merged.Venue.At)
		if merged.Distance <= where.RadiusKm {
			near = append(near, merged)
		}
	}
	slices.SortStableFunc(near, func(a, b Near) int {
		return cmp.Or(strings.Compare(a.Date, b.Date), strings.Compare(a.Time, b.Time), strings.Compare(a.Artist, b.Artist))
	})
	return near, unplaced
}

// detail ranks what an entry tells: coordinates before a time.
func detail(c model.Concert) int {
	rank := 0
	if c.Venue.At != nil {
		rank += 2
	}
	if c.Time != "" {
		rank++
	}
	return rank
}

func sameSpot(a, b model.Venue) bool {
	if a.Name != "" && wrkit.TitleKey(a.Name) == wrkit.TitleKey(b.Name) {
		return true
	}
	return a.At != nil && b.At != nil && distanceKm(*a.At, *b.At) <= sameSpotKm
}

// merge takes the first and fills in from the others what it lacks. What any
// says happened to the concert counts.
func merge(same []model.Concert) Near {
	out := Near{Concert: same[0]}
	for _, c := range same {
		out.Time = cmp.Or(out.Time, c.Time)
		out.Status = cmp.Or(out.Status, c.Status)
		out.Venue.Name = cmp.Or(out.Venue.Name, c.Venue.Name)
		out.Venue.City = cmp.Or(out.Venue.City, c.Venue.City)
		out.Venue.Country = cmp.Or(out.Venue.Country, c.Venue.Country)
		out.Venue.At = cmp.Or(out.Venue.At, c.Venue.At)

		linked := slices.ContainsFunc(out.Links, func(l ConcertLink) bool { return l.Source == c.Source })
		web := strings.HasPrefix(c.URL, "https://") || strings.HasPrefix(c.URL, "http://")
		if web && !linked {
			out.Links = append(out.Links, ConcertLink{Source: c.Source, URL: c.URL})
		}
	}
	return out
}

// distanceKm is the way over the earth as a ball (haversine).
func distanceKm(a, b model.Point) float64 {
	rad := func(degrees float64) float64 { return degrees * math.Pi / 180 }
	half := func(angle float64) float64 { s := math.Sin(angle / 2); return s * s }
	h := half(rad(b.Lat-a.Lat)) + math.Cos(rad(a.Lat))*math.Cos(rad(b.Lat))*half(rad(b.Lon-a.Lon))
	return 2 * earthKm * math.Asin(math.Sqrt(min(1, h)))
}
