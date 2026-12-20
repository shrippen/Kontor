package wrkit

import (
	"testing"

	"kontor/internal/model"
)

func TestValues(t *testing.T) {
	tags := model.Tags{"DATE": {"2001-04-02"}, "ORIGINALDATE": {"19"}, "TRACKNUMBER": {" 3/12"}, "DISCNUMBER": {"x"}}
	for name, c := range map[string]struct{ got, want int }{
		"year":       {Year(tags, "DATE"), 2001},
		"short year": {Year(tags, "ORIGINALDATE"), 0},
		"track":      {Number(tags, model.TagTrack), 3},
		"no disc":    {Number(tags, model.TagDisc), 1},
		"no track":   {Number(model.Tags{}, model.TagTrack), 0},
	} {
		if c.got != c.want {
			t.Errorf("%s: %d, want %d", name, c.got, c.want)
		}
	}
}
