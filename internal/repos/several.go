package repos

import (
	"encoding/json"

	"kontor/internal/model"
)

// Several returns these changes of any library with their steps, by number, in
// two queries however many they are. They lack their Content, see Get.
func (r *Changes) Several(ids []int64) (map[int64]model.Change, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	heads, err := r.list("WHERE id IN (SELECT value FROM json_each(?))", string(list))
	if err != nil {
		return nil, err
	}
	out := make(map[int64]model.Change, len(heads))
	for _, one := range heads {
		out[one.ID] = one
	}

	err = eachRow(r.db, "SELECT change_id, "+stepCols+" FROM steps WHERE change_id IN (SELECT value FROM json_each(?)) ORDER BY change_id, seq",
		[]any{string(list)}, func(row scanner) error {
			var id int64
			step, err := scanStep(prefixed{row, []any{&id}})
			if err != nil {
				return err
			}
			change := out[id]
			change.Steps = append(change.Steps, step)
			out[id] = change
			return nil
		})
	return out, err
}
