package repos

import (
	"database/sql"
	"errors"
	"time"

	"kontor/internal/model"
)

// AddToken keeps a token of the API by the hash of its secret.
func (r *Auth) AddToken(name, hash string, may model.TokenRight, now time.Time) error {
	_, err := r.db.Exec("INSERT INTO api_tokens (name, hash, may, created) VALUES (?, ?, ?, ?)", name, hash, may, now.Unix())
	return err
}

// Tokens lists the tokens, the oldest first.
func (r *Auth) Tokens() ([]model.Token, error) {
	rows, err := r.db.Query("SELECT id, name, may, created FROM api_tokens ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Token
	for rows.Next() {
		var token model.Token
		var created int64
		if err := rows.Scan(&token.ID, &token.Name, &token.May, &created); err != nil {
			return nil, err
		}
		token.Created = time.Unix(created, 0)
		out = append(out, token)
	}
	return out, rows.Err()
}

// TokenMay says what the token of this hash may do; "" if none is kept.
func (r *Auth) TokenMay(hash string) (model.TokenRight, error) {
	var may model.TokenRight
	err := r.db.QueryRow("SELECT may FROM api_tokens WHERE hash = ?", hash).Scan(&may)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return may, err
}

// DropToken removes a token; false if there is none of this number.
func (r *Auth) DropToken(id int64) (bool, error) {
	res, err := r.db.Exec("DELETE FROM api_tokens WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
