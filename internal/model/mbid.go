package model

import "regexp"

var mbid = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// ValidMBID says whether text has the form of a MusicBrainz ID.
func ValidMBID(text string) bool { return mbid.MatchString(text) }
