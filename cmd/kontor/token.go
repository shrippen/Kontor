package main

import (
	"fmt"
	"io"
	"strconv"

	"kontor/internal/model"
)

const (
	tokenCommand = "token"
	// writesFlag lets a new token write.
	writesFlag = "--write"
)

// token lists, makes and revokes the tokens of the HTTP API (A-13).
func (a *app) token(out io.Writer, args []string) error {
	if len(args) == 0 {
		tokens, err := a.auth.Tokens()
		if err != nil {
			return err
		}
		for _, t := range tokens {
			may := string(t.May)
			if t.Barred {
				may = "barred"
			}
			fmt.Fprintf(out, "%d\t%s\t%s\t%s\n", t.ID, t.Created.Format("2006-01-02"), may, oneLine(t.Name))
		}
		return nil
	}
	may := model.TokenReads
	if len(args) == 3 && args[0] == "new" && args[1] == writesFlag {
		may, args = model.TokenWrites, []string{args[0], args[2]}
	}
	if len(args) != 2 || args[1] == writesFlag {
		return errUsage
	}

	switch args[0] {
	case "new":
		secret, err := a.auth.NewToken(args[1], may, "")
		if err != nil {
			return err
		}
		fmt.Fprintln(out, secret)
		return nil
	case "revoke":
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil {
			return errUsage
		}
		return a.auth.RevokeToken(id)
	}
	return errUsage
}
