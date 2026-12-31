package web

import (
	"path"
	"strconv"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/inbox"
)

// confirmView is the page that asks before folders of the inbox move, go to the
// trash or are split, or files that name different books are taken in.
type confirmView struct {
	question
	Mix   *books.Mix // what the files name, or nil
	Stays []string   // files a split leaves in the old folder
}

// askShelve is the question about folders that move or go to the trash.
func askShelve(kind shelveKind, rows []inbox.Shelving) question {
	ask := question{Action: "/eingang/verschieben-alle", Yes: "confirm.yesmove", Leave: "/eingang", Safe: "confirm.undo"}
	if kind == shelveTrash {
		ask.Action, ask.Yes, ask.Risk = "/eingang/loeschen-alle", "confirm.yestrash", riskTrash
	}
	for _, row := range rows {
		one := named{Name: path.Base(row.Folder), From: inboxPlace(row.Folder)}
		if row.Skip != "" {
			one.More = say{Key: "inbox.skip." + row.Skip}
			ask.Stay = append(ask.Stay, one)
			continue
		}
		one.To = model.Place{Root: model.RootTrash}.String()
		if row.To != "" {
			one.To = inboxPlace(row.To)
		}
		ask.Names = append(ask.Names, one)
	}
	if len(ask.Names) == 0 { // nothing to agree to: the page says why
		return question{Title: say{Key: "confirm.none." + string(kind)}, Text: say{Key: "confirm.none"}, Stay: ask.Stay, Leave: ask.Leave}
	}
	ask.Title = many("confirm."+string(kind), len(ask.Names))
	ask.Text = say{Key: "confirm.maybe"}
	return ask
}

// askLane is the question about a book that goes to the other lane.
func askLane(folder, to string) question {
	ask := askShelve(shelveMove, []inbox.Shelving{{Folder: folder, To: "inbox/" + to}})
	ask.Action, ask.Leave = arrivalPath+"/verschieben", arrivalAt("", folder)
	lane := path.Dir(path.Dir(to))
	ask.Fields = []formValue{{folderField, folder}, {"lane", lane}}
	if lane == model.LaneAuto {
		ask.Warn = []said{say{Key: "confirm.lane.auto"}}
	}
	return ask
}

// askSplit is the question about a folder that becomes several.
func askSplit(shown inbox.Splitting) question {
	ask := question{Title: say{Key: "confirm.split", Args: []any{path.Base(withoutInbox(shown.Folder)), len(shown.Parts)}}, Text: say{Key: "confirm.maybe"},
		Action: "/eingang/teilen", Yes: "confirm.yessplit", Leave: "/eingang", Safe: "confirm.undo",
		Fields: []formValue{{folderField, shown.Folder}, {"seen", shown.Seen}}}
	for _, part := range shown.Parts {
		ask.Names = append(ask.Names, named{Name: part.Name, From: inboxPlace(shown.Folder), To: inboxPlace(part.To), More: many("confirm.tracks", part.Tracks)})
	}
	return ask
}

// askMix is the question about files that name different books.
func askMix(found books.Arrival) question {
	return question{Title: say{Key: "confirm.mixed"}, Text: say{Key: "arrival.for", Args: []any{found.Library}},
		Names:  []named{{Name: found.Change.Title, From: inboxPlace(found.Folder), To: libraryPlace(found.Change.Folder)}},
		Action: "/eingang/hoerbuch/einlagern", Yes: "confirm.yesmixed", Leave: arrivalAt("", found.Folder), Safe: "confirm.undo",
		Fields: []formValue{{folderField, found.Folder}, {changeField, strconv.FormatInt(found.Change.ID, 10)}, {"seen", found.Mix.Seen()}}}
}
