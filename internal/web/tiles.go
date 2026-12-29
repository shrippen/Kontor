package web

import (
	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/watch"
)

// tile is a way on from the start page: how much waits there, and what.
type tile struct {
	Name  string
	Link  string
	Count int
	Say   string
}

// Tiles are the three numbers of the menu in words. None to tidy up does not
// mean that all is in order: that takes the verdict of the maintenance. Doubt is
// why something new may be missing.
func (v view) Tiles(state verdict, doubt watch.Doubt) []tile {
	in, news, upkeep := v.Menu.Inbox, v.Menu.News, v.Menu.Upkeep
	return []tile{
		{i18n.T(v.Lang, "tile.inbox"), "/eingang", in.All, v.sayInbox(in)},
		{i18n.T(v.Lang, "tile.news"), newsPath, news.All, v.sayNews(news, doubt)},
		{v.UpkeepName(), "/wartung", upkeep.All, v.sayUpkeep(upkeep, state)},
	}
}

// sayInbox: "2 bereit, 1 in Arbeit, 3 brauchen dich".
func (v view) sayInbox(c model.Count) string {
	if c.All == 0 {
		return i18n.T(v.Lang, "tile.inbox.none")
	}
	open := c.All - c.Ready - c.Working
	needs := "tile.inbox.open"
	if open == 1 {
		needs = "tile.inbox.one"
	}
	return v.parts(part{"tile.inbox.ready", c.Ready}, part{"tile.inbox.working", c.Working}, part{needs, open})
}

func (v view) sayNews(c model.Count, doubt watch.Doubt) string {
	switch {
	case c.All > 0:
		return i18n.T(v.Lang, "tile.news.latest", c.Latest)
	case doubt.Unread:
		return i18n.T(v.Lang, "tile.news.unread")
	case doubt.Unasked:
		return i18n.T(v.Lang, "tile.news.unsure")
	case doubt.Lacking:
		return i18n.T(v.Lang, "tile.news.lacking")
	case c.Maybe > 0:
		return i18n.T(v.Lang, "tile.news.maybe")
	case doubt.Undated:
		return i18n.T(v.Lang, "tile.news.undated")
	}
	return i18n.T(v.Lang, "tile.news.none")
}

// sayUpkeep names folders and covers, which most entries lack: "5 Ordner, 9
// ohne Cover". Other findings alone are not told apart. What went wrong comes first.
func (v view) sayUpkeep(c model.Count, state verdict) string {
	wrong := i18n.T(v.Lang, "tile.upkeep.wrong")
	switch {
	case c.All == 0 && state.Fine():
		return i18n.T(v.Lang, "tile.upkeep.none")
	case c.All == 0 && state.Any():
		return wrong
	case c.All == 0:
		return i18n.T(v.Lang, "tile.upkeep.unread")
	case state.Any():
		return wrong + " " + v.sayUpkeep(c, verdict{})
	case c.Misplaced+c.Coverless == 0:
		return i18n.T(v.Lang, "tile.upkeep.other")
	}
	return v.parts(part{"tile.upkeep.folders", c.Misplaced}, part{"tile.upkeep.covers", c.Coverless})
}

// part is a number with the key of its text.
type part struct {
	key   string
	count int
}

// parts joins the parts and leaves out those that are 0.
func (v view) parts(all ...part) string {
	out := ""
	for _, p := range all {
		if p.count == 0 {
			continue
		}
		if out != "" {
			out += ", "
		}
		out += i18n.T(v.Lang, p.key, number(v.Lang, p.count))
	}
	return out
}
