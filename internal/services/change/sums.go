package change

import (
	"context"
	"fmt"
	"path"

	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// Held lists every file below a folder with its hash.
func Held(ctx context.Context, folders files.Folders, folder model.Place) ([]plan.Held, error) {
	names, err := scan.Names(folders, folder)
	if err != nil {
		return nil, err
	}
	return Sums(ctx, folders, folder, names)
}

// Sums lists the files named, by their names below the folder, with their
// hashes, as a change holds them: a file written to later is refused.
func Sums(ctx context.Context, folders files.Folders, folder model.Place, names []string) ([]plan.Held, error) {
	out := make([]plan.Held, 0, len(names))
	for _, name := range names {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		sum, err := scan.SumAt(folders, model.Place{Root: folder.Root, Rel: path.Join(folder.Rel, name)})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, plan.Held{Name: name, Sum: sum})
	}
	return out, nil
}
