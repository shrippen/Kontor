package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"kontor/internal/model"
)

// Compared returns the release an album is compared with; ok says whether
// there is one.
func (r *Albums) Compared(folder string) (out model.Compared, ok bool, err error) {
	var release string
	var asked int64
	err = r.db.QueryRow("SELECT release, asked, change_id FROM compared WHERE folder = ?", folder).Scan(&release, &asked, &out.Change)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	out.Asked = time.Unix(asked, 0)
	err = json.Unmarshal([]byte(release), &out.Release)
	return out, err == nil, err
}

// SetCompared keeps the release an album is compared with, the service's
// answer included: the English names are read from it.
func (r *Albums) SetCompared(folder string, compared model.Compared) error {
	data, err := json.Marshal(compared.Release)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("INSERT OR REPLACE INTO compared (folder, release, asked, change_id) VALUES (?, ?, ?, ?)",
		folder, string(data), compared.Asked.Unix(), compared.Change)
	return err
}

// DropCompared forgets the comparison of an album.
func (r *Albums) DropCompared(folder string) error {
	_, err := r.db.Exec("DELETE FROM compared WHERE folder = ?", folder)
	return err
}
