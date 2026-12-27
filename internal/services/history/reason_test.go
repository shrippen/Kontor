package history

import (
	"testing"

	"kontor/internal/model"
)

func TestTrashReason(t *testing.T) {
	for want, change := range map[TrashReason]model.Trashed{
		TrashReplaced: {Kind: model.ChangeImport, Replaced: true},
		TrashImported: {Kind: model.ChangeImport},
		TrashEdited:   {Kind: model.ChangeEdit},
		TrashText:     {Kind: model.ChangeText},
		TrashDeleted:  {Kind: model.ChangeShelve},
		TrashPicture:  {Kind: model.ChangePicture},
		TrashRemoved:  {Kind: model.ChangeRemove},
		TrashRetired:  {Kind: model.ChangeShelve, Retired: true},
		TrashUndone:   {Kind: model.ChangeUndo, Retired: true},
		TrashOther:    {Kind: model.ChangeMove},
	} {
		if got := reasonOf(change); got != want {
			t.Errorf("%+v: %s, want %s", change, got, want)
		}
	}
}
