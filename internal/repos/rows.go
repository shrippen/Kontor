package repos

import "database/sql"

// The only place that walks over result rows: a loop of its own that forgets
// rows.Err hands out half a list as if it were the whole one.

// rowSource is a database or a transaction.
type rowSource interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// eachRow runs query and calls take for every row.
func eachRow(q rowSource, query string, args []any, take func(row scanner) error) error {
	rows, err := q.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		if err := take(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// collect returns what read makes of each row; nil without rows.
func collect[T any](q rowSource, query string, args []any, read func(scanner) (T, error)) ([]T, error) {
	var out []T
	err := eachRow(q, query, args, func(row scanner) error {
		one, err := read(row)
		out = append(out, one)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// keyed returns the rows by their key, the last of a key winning; an empty map
// without rows.
func keyed[K comparable, V any](q rowSource, query string, args []any, read func(scanner) (K, V, error)) (map[K]V, error) {
	out := map[K]V{}
	err := eachRow(q, query, args, func(row scanner) error {
		key, value, err := read(row)
		out[key] = value
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// grouped returns the rows of each key in their order; an empty map without rows.
func grouped[K comparable, V any](q rowSource, query string, args []any, read func(scanner) (K, V, error)) (map[K][]V, error) {
	out := map[K][]V{}
	err := eachRow(q, query, args, func(row scanner) error {
		key, value, err := read(row)
		out[key] = append(out[key], value)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// single reads a row of one column.
func single[T any](row scanner) (value T, err error) {
	err = row.Scan(&value)
	return value, err
}

// pair reads a row of a key and its value.
func pair[K comparable, V any](row scanner) (key K, value V, err error) {
	err = row.Scan(&key, &value)
	return key, value, err
}

// member reads a row of one column as a member of a set.
func member[K comparable](row scanner) (key K, in bool, err error) {
	err = row.Scan(&key)
	return key, true, err
}
