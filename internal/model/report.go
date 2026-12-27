package model

// ReportEvery is how often the report is sent; "": never.
type ReportEvery string

const (
	ReportDaily  ReportEvery = "daily"
	ReportWeekly ReportEvery = "weekly"
)

// Happened names what a time brought, for the report.
type Happened struct {
	Albums    []string // new in the music
	Completed []string // albums that got their lacking tracks
	Replaced  []string // albums that took the place of those there
	Books     []string // taken into a library of audiobooks
	Failed    []string // whose change failed
}
