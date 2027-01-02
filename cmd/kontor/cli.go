package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/prepare"
	"kontor/internal/settings"

	"golang.org/x/term"
)

const (
	listLimit = 50

	replaceFlag = "--replace"
	joinFlag    = "--join"
)

// previewFlags are what preview may do with the album that is there.
var previewFlags = map[string]prepare.PreviewMode{replaceFlag: prepare.PreviewReplace, joinFlag: prepare.PreviewJoin}

const usage = `usage:
  kontor serve                       run the server
  kontor healthcheck                 exit 0 if the server answers
  kontor version
  kontor search <folder>             find the releases an inbox folder may be
  kontor preview [--replace|--join] <folder> [release]
                                     plan the import of an inbox folder, as a
                                     MusicBrainz release (ID or address) or
                                     with its own tags; --replace also puts the
                                     album the page "Inbox" names as already in
                                     the library in the trash, in the same
                                     change: the folder must be searched by the
                                     running server first, no release means the
                                     one the page names, another is refused;
                                     --join instead copies only the tracks
                                     that album lacks into its folder
  kontor show <change>               list the steps of a change
  kontor apply <change>              carry out a planned change
  kontor undo <change>               take an applied change back
  kontor retry <change>              go on taking back a stuck change
  kontor changes                     list the latest changes
  kontor adopt [library]             this is the library: one of "libraries" in
                                     kontor.yaml by its name, without a name the
                                     music; once for an empty one, always once
                                     for one with a name, also after it got a
                                     new one, or if its file .kontor-library is
                                     gone; without a name also the inbox: it takes
                                     the file .kontor-inbox there, or writes a
                                     new one
  kontor scan                        read what is new in the library and in
                                     those of "libraries"
  kontor rebuild                     read every album and book anew from the
                                     files, after a copy of kontor.db; only
                                     while the server is stopped
  kontor restore                     list the copies of kontor.db
  kontor restore <copy>              put one in its place, by its name or path;
                                     only while the server is stopped; the
                                     database there was stays beside it
  kontor beets <library.db>          take over what only beets knows, and
                                     list where it differs from the files
  kontor token                       list the tokens of the HTTP API
  kontor token new [--write] <name>  make one; it is shown this once. With
                                     --write it may also import a preview, take
                                     a change back, watch an artist and hide a
                                     suggestion
  kontor token revoke <number>       end one
  kontor password                    set the password for the pages; signs
                                     everyone out`

var errUsage = errors.New(usage)

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(out, version)
		return nil
	case "healthcheck":
		// Docker asks every few seconds: leave the database alone.
		listen, err := settings.ListenOf(configDir())
		if err != nil {
			return err
		}
		return healthy(ctx, listen)
	case "restore":
		// Before the database is opened: it may be damaged or gone.
		return restore(out, args[1:], time.Now())
	}

	if args[0] == "serve" {
		return serveOnTrial(ctx)
	}
	a, err := open()
	if err != nil {
		return err
	}
	defer a.db.Close()

	err = a.do(ctx, out, args[0], args[1:])
	// A failed command may still have finished an interrupted change.
	a.tellNow(ctx)
	return err
}

// do runs a command that needs the database.
func (a *app) do(ctx context.Context, out io.Writer, command string, args []string) error {
	if command == tokenCommand {
		return a.token(out, args)
	}
	mode := prepare.PreviewAdd
	if command == "preview" && len(args) > 0 {
		if flagged, ok := previewFlags[args[0]]; ok {
			mode, args = flagged, args[1:]
		}
	}

	switch len(args) {
	case 0:
		return a.plain(ctx, out, command)
	case 1:
		switch command {
		case "preview":
			return a.preview(ctx, out, args[0], "", mode)
		case "search":
			return a.search(ctx, out, args[0])
		case "beets":
			return a.beets(out, args[0])
		case "adopt":
			return a.adopt(out, args[0])
		}
		return a.onChange(out, command, args[0])
	}
	if command == "preview" && len(args) == 2 {
		return a.preview(ctx, out, args[0], args[1], mode)
	}
	return errUsage
}

// plain handles the commands without arguments.
func (a *app) plain(ctx context.Context, out io.Writer, command string) error {
	switch command {
	case "changes":
		return a.list(out)
	case "adopt":
		return a.adopt(out, model.MusicLibrary)
	case "password":
		return a.password(out)
	case "scan":
		return a.scanAll(ctx, out)
	case "rebuild":
		return a.rebuild(ctx, out)
	}
	return errUsage
}

// adopt makes the folder of a library the one Kontor knows, and says what it did.
func (a *app) adopt(out io.Writer, name string) error {
	if a.libraries[name] == nil {
		return fmt.Errorf("%s names no library %q", settings.FileName, name)
	}
	inbox := a.set.Folders()[model.RootInbox]
	tell := func(did change.InboxAdoption, waiting []int64) {
		fmt.Fprintf(out, inboxAdopted[did]+"\n", inbox)
		if len(waiting) > 0 {
			fmt.Fprintf(out, inboxWaiting+"\n", waiting)
		}
	}
	if err := a.libraries.Adopt(name, tell); err != nil {
		return err
	}
	if name == model.MusicLibrary {
		fmt.Fprintln(out, "the music is adopted")
		return nil
	}
	fmt.Fprintf(out, "the library %q is adopted\n", name)
	return nil
}

// inboxWaiting warns of a wrong adopt: there is no refusal, as a change that
// waits could never end if the inbox is new indeed.
const inboxWaiting = "changes %v wait for the inbox: Kontor goes on with them in this folder. " +
	"If it is not their disk, mount that one and run \"kontor adopt\" again"

// inboxAdopted says what adopt did with the inbox.
var inboxAdopted = map[change.InboxAdoption]string{
	change.InboxKept:   "the inbox %s is as known",
	change.InboxMarked: "the inbox %s got a new mark",
	change.InboxTaken:  "the mark of the inbox %s is the known one now",
	change.InboxAbsent: "there is no inbox %s yet",
}

// onChange handles the commands that name a change by its number.
func (a *app) onChange(out io.Writer, command, number string) error {
	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil {
		return errUsage
	}

	if !slices.Contains([]string{"show", "apply", "retry", "undo"}, command) {
		return errUsage
	}
	found, err := a.changes.Get(id)
	if err != nil {
		return err
	}
	if command == "show" {
		return a.show(out, found)
	}

	service, err := a.libraries.Of(found)
	if err != nil {
		return err
	}
	switch command {
	case "apply":
		if err := service.Apply(id); err != nil {
			return err
		}
		fmt.Fprintf(out, "change %d applied\n", id)
		return nil
	case "retry":
		if err := service.Retry(id); err != nil {
			return err
		}
		fmt.Fprintf(out, "change %d taken back\n", id)
		return nil
	case "undo":
		reverse, err := service.Undo(id)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "change %d taken back by change %d\n", id, reverse.ID)
		return nil
	}
	return errUsage
}

func (a *app) preview(ctx context.Context, out io.Writer, folder, release string, mode prepare.PreviewMode) error {
	var found prepare.Preview
	var err error
	switch mode {
	case prepare.PreviewReplace:
		found, err = a.inbox.PreviewReplace(ctx, folder, release)
	case prepare.PreviewJoin:
		found, err = a.inbox.PreviewJoin(ctx, folder, release)
	default:
		found, err = a.inbox.Preview(ctx, folder, release, model.OriginOwner)
	}
	if err != nil {
		return err
	}
	if err := a.show(out, found.Change); err != nil {
		return err
	}
	if found.Existing != "" {
		fmt.Fprintf(out, "already in the library: %s\n", oneLine(found.Existing))
	}
	for _, file := range found.Others {
		fmt.Fprintf(out, "stays behind: %s\n", oneLine(file.Name))
	}
	return nil
}

// search prints one release a line: ID, MusicBrainz' score, Kontor's
// match, name, what tells it apart.
func (a *app) search(ctx context.Context, out io.Writer, folder string) error {
	found, err := a.inbox.Search(ctx, folder)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		fmt.Fprintln(out, "no release found")
		return nil
	}
	for _, c := range found {
		match := fmt.Sprintf("%d %%", match.Percent(c.Match))
		if c.Unscored != "" {
			match = "–"
		}
		fmt.Fprintf(out, "%s\t%d\t%s\t%s – %s\t%s\n", oneLine(c.ReleaseID), c.Score, match, oneLine(c.Artist), oneLine(c.Title), oneLine(details(c)))
	}
	return nil
}

// details is e.g. "1994 DE CD, 11 tracks, Harbour Records FS-1".
func details(c model.Candidate) string {
	var first []string
	if c.Year > 0 {
		first = append(first, strconv.Itoa(c.Year))
	}
	for _, part := range []string{c.Country, c.Format} {
		if part != "" {
			first = append(first, part)
		}
	}
	out := strings.Join(first, " ") + fmt.Sprintf(", %d tracks", c.Tracks)
	if label := strings.TrimSpace(c.Label + " " + c.CatalogNumber); label != "" {
		out += ", " + label
	}
	if c.Wide {
		out += ", found by the wider search only"
	}
	if c.Unscored != "" {
		out += ", not scored: " + c.Unscored
	}
	return out
}

func (a *app) beets(out io.Writer, file string) error {
	differences, err := a.library.FromBeets(file)
	if err != nil {
		return err
	}
	for _, d := range differences {
		fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", d.What, oneLine(d.Folder), oneLine(d.Beets), oneLine(d.Kontor))
	}
	return nil
}

func (a *app) list(out io.Writer) error {
	changes, err := a.changes.Latest(listLimit)
	if err != nil {
		return err
	}
	for _, c := range changes {
		fmt.Fprintf(out, "%d\t%s\t%s\t%s\t%s", c.ID, c.When().Format("2006-01-02 15:04"), c.Kind, c.Told(), oneLine(c.Title))
		if c.Library != model.MusicLibrary {
			fmt.Fprintf(out, "\tlibrary %s", oneLine(c.Library))
		}
		fmt.Fprintln(out)
	}
	return nil
}

func printChange(out io.Writer, c model.Change) {
	fmt.Fprintf(out, "change %d: %s %q, %s\n", c.ID, c.Kind, c.Title, c.Told())
	if c.Library != model.MusicLibrary {
		fmt.Fprintf(out, "  library %s\n", oneLine(c.Library))
	}
	if c.Note != "" {
		fmt.Fprintf(out, "  %s\n", oneLine(c.Note))
	}
	if c.Moves() {
		from, to := c.Route()
		fmt.Fprintf(out, "  from folder %s\n    to %s\n", oneLine(from), oneLine(to))
	} else if c.Replaces != "" {
		fmt.Fprintf(out, "  replaces %s: its files go to the trash\n", oneLine(c.Replaces))
	}
	for _, d := range c.Doubts {
		if d.Kind == model.DoubtFrayed {
			fmt.Fprintf(out, "  lacks at most its last moment: %s\n", oneLine(d.Name))
			continue
		}
		fmt.Fprintf(out, "  not proven better: %s %s\n", d.Kind, oneLine(d.Name))
	}
	if len(c.Joins) > 0 {
		fmt.Fprintf(out, "  joins %s: only the lacking tracks, what is there stays\n", oneLine(c.Folder))
	}
	steps, originals := change.Originals(change.View(c))
	for _, step := range steps {
		if step.From == "" {
			fmt.Fprintf(out, "  %s %s\n", step.Kind, oneLine(step.To))
		} else {
			fmt.Fprintf(out, "  %s %s\n    to %s\n", step.Kind, oneLine(step.From), oneLine(step.To))
		}
		if step.DropsImages {
			fmt.Fprintln(out, "    - embedded pictures")
		}
		if step.KeepsImages {
			fmt.Fprintln(out, "    embedded pictures stay in the tracks")
		}
		for _, tag := range step.Tags {
			printTag(out, tag)
		}
	}
	if originals > 0 {
		fmt.Fprintf(out, "  the originals go to the trash (%d files)\n", originals)
	}
}

// coverSaid is what show says of the archive's answer to an album without a
// cover.
var coverSaid = map[model.ArchiveAnswer]string{
	model.ArchiveFound:   "cover from the Cover Art Archive",
	model.ArchiveNone:    "no cover: the Cover Art Archive has none",
	model.ArchiveFailed:  "no cover: the Cover Art Archive gave no usable answer",
	model.ArchiveBlocked: "no usable cover: a broken file of the album has the name",
}

// show prints a change and what its report says of cover and genres.
func (a *app) show(out io.Writer, c model.Change) error {
	report, err := a.changes.Report(c.ID)
	if err != nil {
		return err
	}
	printChange(out, c)
	if report != nil && report.Archive != "" {
		fmt.Fprintf(out, "  %s\n", coverSaid[report.Archive])
	}
	if report != nil && report.NoGenres != "" {
		fmt.Fprintf(out, "  no genres from Last.fm: %s\n", oneLine(report.NoGenres))
	}
	return nil
}

// printTag marks a new tag with "+", a removed one with "-" and a changed
// one with "~".
func printTag(out io.Writer, tag change.TagView) {
	name := oneLine(tag.Name)
	switch tag.Kind {
	case change.TagRemoved:
		fmt.Fprintf(out, "    - %s: %q\n", name, tag.Was)
	case change.TagNew:
		fmt.Fprintf(out, "    + %s: %q\n", name, tag.Will)
	default:
		fmt.Fprintf(out, "    ~ %s: %q becomes %q\n", name, tag.Was, tag.Will)
	}
}

// password asks for the new password twice. On a terminal it is not shown;
// piped in, it is the first two lines.
func (a *app) password(out io.Writer) error {
	read := readLine(bufio.NewReader(os.Stdin))
	fmt.Fprint(out, "New password: ")
	first, err := read()
	if err != nil {
		return err
	}
	fmt.Fprint(out, "\nOnce more: ")
	second, err := read()
	if err != nil {
		return err
	}
	fmt.Fprintln(out)
	if first != second {
		return errors.New("the two passwords differ")
	}
	if err := a.auth.SetPassword(first); err != nil {
		return err
	}
	fmt.Fprintln(out, "Password set.")
	return nil
}

// readLine reads a line without showing it, if stdin is a terminal.
func readLine(in *bufio.Reader) func() (string, error) {
	return func() (string, error) {
		fd := int(os.Stdin.Fd())
		if term.IsTerminal(fd) {
			line, err := term.ReadPassword(fd)
			return string(line), err
		}
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
}
