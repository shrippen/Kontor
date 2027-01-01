# Architecture

How this repository is meant to be built. Where the code differs today is listed under
"Known deviations". Change this file in the PR that changes the structure.

## What it does

Kontor keeps one music collection in order for one user, next to Navidrome: it takes in
folders from the inbox, tags and files them, fetches new releases through plugins, and
maintains tags, covers, lyrics and folders. The music files are the truth; every change to
them is planned, shown, logged and can be taken back.

## Building blocks

All under `internal/` unless the path starts elsewhere.

| Path | Its one task |
|---|---|
| `cmd/kontor/` | The program: opens the database, wires the parts (`wire*.go`; `wire.go` names all environment variables), lists the queues (`queues.go`) and the other background runs, starts the server. Decides nothing. Saved settings end `serve`, and the program runs itself again in its place (`again.go`): once nobody writes, or after 10 minutes. Should it not come up with them, the version before comes back (`settings/trial.go`). |
| `cmd/kontor/cli.go` | The command line, a second way to work besides the pages. Each command for the work (search, preview, show, apply, undo, retry, changes, adopt, beets, password, token) calls one service and prints its answer, `scan` those of the music and the audiobooks, as does `rebuild`, which reads all anew, after a copy of the database and not beside the server (`rebuild.go`: a lock in the config folder); `restore` puts a copy of the database back, under the same lock and without opening the one there is; `serve`, `healthcheck` and `version` run the program. It builds no part of the program: `wire*.go` do. |
| `web/` | Pages, forms, live progress. A page reads only what is already in the database. Also the HTTP API below `/api/v1/` (`api.go`, described in `openapi.yaml`): JSON from the same services, by token alone; it starts a scan and a search. With a token that may write it also stores the preview of a number, takes one change back, watches an artist and hides a suggestion (`apichange.go`), nothing else. The sound (`/ton/...`, `listen.go`) is no page: it reads the file, or has it converted, as it is heard; a list of tracks or chapters that needs the disk is a fragment below `/ton/`, fetched by a button (`hear.go`). Errors it says in the owner's language, by the error's words (`plain.go`, `plainpages.go`); a refused request gets a page of its own (`errorpage.go`). The sign in the header and `/laeuft` (`activity.go`) read what the queues and runs hold in memory, the downloads in line and the chores `cmd/kontor` notes (`chores.go`); `static/pathbuilder.js` holds the rules of the builder and gets their markup (`pathask.js`: asking and lock, `pathsuggest.js`: completion) from `/einstellungen/pfade/bausteine` (`builder.go`, template `path-builder`); it reads no path itself. `static/activity.js` asks often while something is at work, else each minute, and takes the answers of `/stand` while a scan shows. While something plays, `static/swap.js` fetches pages itself and swaps their content (`swap.go`: redirects, the build of the pages). The inbox sends the preview and import of a row itself and names the row in `halten=`, so that it stays in its block (`inboxrows.go`), once gone from what took it (`inbox.Left`); it never sends twice and says a refusal as `swap.js` does (`held.js`). |
| `services/` | The application logic, one package per topic: `inbox`, `waiting`, `library`, `albumcare`, `books`, `originals`, `bookcare`, `watch`, `discover`, `volumes`, `concerts`, `fetch`, `history`, `auth` (the password, the sign-in at an OpenID Connect provider, who is signed in, the tokens of the API), `menu`, `lyrics`, `health`, `setup`, `supply`; planned: `structure`. Four serve the other topics: `jobs`, `change`, `rounds` and `background`; `prepare` serves the inbox alone, `originals` builds on `books`, `bookcare` on both, `albumcare` on `library`. |
| `services/library/` | The catalogue of the music and what is done with it from the pages. `byartist.go`: the albums of an artist, by the MusicBrainz ID or the name alone. `quick.go`: the albums and artists for the search from anywhere (`/suche`), as `services/books/quick.go` the books; pages and actions of it are links that `web/` names. `hints.go` keeps the maintenance proposals until something is written to the database. `ending.go`: gives the files of an album the extension of their content, by renaming alone. `builder.go`: the builder of the path rules takes the section apart, writes changed rules back and shows them on one album of each kind. `heard.go`: asks AcoustID in the quiet hours what the files are, fingerprinted anew (the prints for doubles are too short), and keeps where `checks` says the tags are wrong. What is done to many albums at once is `services/albumcare`, which registers here the guard of the music's `change.Service`, what to ask whether a run goes on (the proposals are then worked out once, at its end) and that loudness can be measured. Without the guard no edit gets the value of an album. |
| `services/albumcare/` | The runs over many albums of the music; it uses `library`, never the other way round: changed tags, genres by the rules and merged spellings (`many*.go`, `spellings.go`), moves by the path rules (`move*.go`), loudness (`loud*.go`, `disc_back.go`) and albums that are there twice (`twice*.go`). A preview in memory, then per album a change of its own that keeps the number of its run, so that the run is taken back as one; other services hand it tasks (`Task`). It writes the discs of an album all or none; as the guard of the music's `change.Service`, registered by `New`, it refuses a preview that gives one disc the value of the album, unless its run applies it. Of two albums that hold the same `twice.go` reads what `checks` needs (fingerprints, damage, links, what a removal takes: the discs, or the folder above them) and asks again under the lock of the writer, right before each change, that both are as shown. The ratings players keep in MP3 files are read by a function `cmd/kontor` hands in (`files/audio`). |
| `services/books/` | The libraries of audiobooks besides the music: reads each into a catalogue of its own and shows it. A book is a folder, those for discs (`CD1`) included. Only the look at the folders keeps changes waiting, not the reading. Its inbox lists the books in `auto/<library>` and `preview/<library>`, joins their files in `work/` and plans the import; the owner starts both, or Kontor for a sure book in `auto` (`auto.go`; what holds one back: `held.go`): every file names the same ASIN, title and authors, and the length is within a minute of what Audible says. It asks Audible for that once per ASIN and keeps the answer with the waiting book. The owner moves a book between the two folders (`lane.go`), a change of its library; what he entered goes with it. A book that a change moves stays on the list as it is until that is over. Its jobs have a queue of their own, as a joining takes long, and what the owner asks of Audible, Audnexus and MusicBrainz has another beside it: the answer is kept with the waiting book, and he takes from it field by field, the cover and the chapters too; MusicBrainz offers no ASIN or description, and is never asked by itself; the cover of its offer comes from the Cover Art Archive, asked with the release. A cover is loaded with the answer and kept in the database as long as the book; pages show that copy. A book whose folder is gone is on no list, but kept for 30 days: a disk may only not be mounted. What the owner began with, or was taken in before, Kontor knows by the ASIN of its files in whatever folder (`marks.go`), and leaves it to him. |
| `services/bookcare/` | The upkeep of the books on the shelves; it uses `books`, which only tells it of its scans, and `originals`. One book gets other fields or another cover (`edit.go`): in the queue of what is put right, a job reads the files and stores the preview (`plan.EditBook`), a second applies it; the fields and their form are those of the inbox of `books`, which also loads the cover of Audible. Series and part change only if all files speak of the same one or of none (`plan.SeriesUnclear`, kept in the catalogue). Files that name several books are levelled only on the owner's word; books in folders below are left alone. What they need (`care.go`, G-07) is told from the catalogue; the path rules are those the import uses. Many books are put right in one run (`fix.go`; `move.go` for the folders): the owner picks from a list made from the catalogue (for the folders also from the names of what lies around the books, `apart.go`: a file of no book holds back those it may belong to; a job of its own queue looks after each scan and run, or when a page has no fresh answer, and keeps it in memory, `look.go`), the run looks at each book again and leaves out what is not as shown, and each is a change of its own. A moved book gets its new folder in the catalogue at once, so that the next one of the run sees which places are free. A change keeps the number of its run, so that the whole run can be taken back (`back.go`), after a restart too: the newest change first, each by its own undo. A book whose tags name no author, or whose place is another's, never moves, though its `desc.txt` is saved, so the catalogue keeps whether author and title are from the tags or the folder. Runs have a queue of their own, and a library is read again only once its run is over; one that has not begun holds no reading up while a run over originals is due. A run that has begun waits while a reading has folders still unknown. Many originals go to the trash in one run of the same queue (`originals_run.go`): the owner ticks, is asked once, and each goes the way of a single one (`originals`); a disk that is gone or full ends the run. All have one number, above those of the runs of each library, by which the whole run is taken back, in all libraries. |
| `services/originals/` | The originals of the audiobooks. It uses `books` for the libraries and their catalogues, never the other way round. The originals in `backup` (`originals.go`) have a catalogue of their own, and each is matched with the books of all libraries: sure, unsure or none (`match.go`, no disk and no database; G-07). Before one may go, a run of its own queue decodes it and its m4b to their ends and compares the lengths (`check.go`); measured lengths replace those of the heads, and whether a check still holds is told when it is read, from the stamps of both sides. The run waits while a library is read or a change is at work. It reads no library itself: for one in which a change ended it orders the scan from `cmd/kontor`, on the way a change rings it. `Match.MayGo` alone says whether it may be offered. The page `/wartung/originale` shows them (`review.go`): matched once until something is written or read, and it has `backup` read when it was not yet or an original came back. Its button moves one original to the trash (`retire.go`), as a change of the library of its book, in the queue of what is put right: only if the disk is as checked, which the guard of the change asks again under the lock of the writer, whoever applies it: `books` guards the changes of its libraries and refuses to retire as long as this service has not registered (`GuardRetire`). What was retired is left out until `backup` is read anew, and does not count as a change the library has to be read for (`repos.Changes.Ended`). |
| `services/prepare/` | What taking a folder of the inbox into the library would do: asks MusicBrainz, the sources of lyrics, Last.fm, AcoustID and, for an album without a cover, the Cover Art Archive (by the chosen release alone) and keeps their answers (of the archive only "nothing there"), has loudness, tempo and key found, gives tags, paths, cover and lyrics, plans the replacing or completing of an album that is there, and stores the preview. It also says why a replacement is not proven better, by the rules `cmd/kontor` hands in from `checks`. It changes no file and knows nothing of the queue, the stored searches or the page. With each preview it stores why the release was taken and where each field comes from (`report.go`; who asks hands in the releases of the search). `cmd/kontor` builds it and hands it to `services/inbox`. |
| `services/discover/` | Music the library lacks (#285): similar artists, asked of the sources, and studio albums of its own artists, from the discographies it shares with `watch` (`repos.Watched`). Weighed by the plays of Navidrome, else by albums. `ReadPlays` reads them, also while nothing is suggested, once for runs close together. A run asks about a few artists, keeps the answers for weeks and stores the list of similar artists (`checks/similar.go`); the page reads the database alone. |
| `services/volumes/` | Which volumes a series of audiobooks lacks and which are announced (#372): asks Audible, on request only, for every series at Audible that holds books of it (by their ASIN) and every edition in them, and renews what was asked once a week in the quiet hours. The books of the shelf and those waiting in the inbox count as there; `checks/volumes.go` says what is lacking when a page is shown. |
| `services/concerts/` | Announced concerts (#378) of the watched and the most heard artists, asked of Ticketmaster (with a key) and MusicBrainz by night and on request; each artist again after a week; who is heard by the plays `services/discover` reads, a function `cmd/kontor` hands in; rows of Ticketmaster gone after two without (`Expire`, also run by `cmd/kontor` without a search). The place of `kontor.yaml` is sent to nobody: `checks/concerts.go` merges and tells what is near when a page is shown. |
| `services/lyrics/` | The texts of songs on request: searches the sources, keeps what was found for the page, edits and shifts, turns `.txt` into `.lrc`, marks a track as instrumental. It writes beside the tracks through `services/change` only, never into a tag, in a queue of its own. `.txt` of many albums are written one by one in the run over many albums of `services/albumcare`, which `web/` hands the tasks (`albumcare.Task`), so that they are taken back as one; what an album is to get, how that is kept and done is `services/lyrics` (`manytask.go`), which `cmd/kontor` registers with `services/albumcare`; a search over many albums is one job of a second queue, so that a single search does not wait; its sure finds are written in that run too. |
| `services/menu/` | The numbers beside the points of the menu. It adds up what functions of the other services count, handed in by `cmd/kontor`, and remembers it until something is written to the database (`repos.Pulse`), by this program or another. |
| `services/history/` | The changes of all libraries: the pages of the history, undo and retry, how an album came in (`origin.go`, read on its own, not with the list of changes), and the trash (`trash.go`): a job has each `services/change` list what lies in its trash, with sizes, and keeps per library and change at rest what is still there, in memory; the page shows that and the rest as one sum, and reads the steps only of changes the count does not know. A trash whose folder is gone, or that has none of the files it had and lies on another device than they did (where no look saw that yet: that holds nothing at all), is said to be perhaps not mounted. A change whose undo is not over counts as not at rest. Putting back is undo. |
| `services/health/` | Whether collection and Kontor are well: measures free space (a disk has two seconds to answer, and is not asked again while it has not), counts each trash once a day (with the count of `services/change` that the page of the trash uses, and says how many folders it could not read), keeps a year of days, how scans ended and what was last heard of each outside service, and counts the warnings for the menu. Says whether collection is in order and what holds Kontor up (`order.go`: the start page and the maintenance ask; unlike its own pages it asks the other services each time). Sends the report (`digest.go`): at 8:00, what came in, waits, failed and warns since the end of the last period, which is kept and moves only once the message went; after a start only once the disks were measured, or after a quarter of an hour; after a standby once they were measured anew, or after 75 minutes. What other services know comes in as their functions (`cmd/kontor/health.go`). `cmd/kontor` hears the outside services in the one transport all drivers end in (`outside.go`); no address and no error text is kept. Also the diagnosis report (`diagnosis*.go`): YAML of what is named there, nothing else, errors by their kind; what it cannot know comes from `cmd/kontor/diagnosis.go`. |
| `services/setup/` | The settings from the pages (#477). Gathers changes of `kontor.yaml` and of the keys of other services in a draft in memory, over all pages; takes none Kontor could not start with (`settings.Check`, and `Works` of `cmd/kontor` for the rules); saves all at once, after the password if one is guarded (`settings.Field.Watch`), and has Kontor start anew. `ring.go`: the keys as they were at the start, from the environment or unsealed from the table `secrets`; who needs one gets it from there, in `cmd/kontor`. How a section is changed and the rest of the file left to the byte is `settings/patch.go`, which alone sets values and spells out aliases (`spread.go`), for the builder of `paths` too; what may be entered, `settings/fields.go`. The rule pages of `services/library` put their sections into the same draft (`library.RuleStore`). |
| `services/supply/` | Gets the plugins from the releases of a repository on the owner's Git server (#478). `supply.go`: the source with its access, sealed together in the table `secrets`; the sign-in by OAuth and its renewal. `offers.go`: the newest package of each plugin. `install.go`: loads one, compares its checksum, unpacks it beside the one in place, has it describe itself walled in, and swaps both once no plugin works (`fetch.Service.Still`). A failure leaves the one in place. What it found and its one job are in memory only. |
| `services/jobs/` | Queues runs, one after the other: what the owner asks for, and some that Kontor starts itself. Cancels them and brings those with data back after a restart. It locks no folder, and the other background runs do not go through it ("Known deviations"). A job with data is kept in the table `jobs` and comes back after a restart (`journal.go`, `data.go`); each service says per kind how. A run over many albums or books keeps what each is to get and its number; which have it the history tells. A job that brought the program down three times is given up. |
| `services/background/` | Work a service runs beside its caller: after the end nothing starts, and the end waits until nothing runs. Fetching and the plugins use it. |
| `services/rounds/` | Asking an outside service about one thing after the other: which are due, when to leave the service for this round, and whether it is disturbed (cut short, or failures and no answer). It asks nobody and reads no clock. |
| `services/change/` | The only way to alter music files: preview, apply, undo, repair after a crash. One service per library; `Libraries` finds that of a change. It keeps what its library last answered about whether it can be written (`writable.go`), for the pages: they read that, a job asks anew. The music's also lays the mark of the inbox, which all libraries share (`inboxmark.go`): at the first folder that comes in, or once the watch finds a file in a lane, never while read-only; a new database takes the one it finds. Without it no folder comes in, and a change that takes from or puts into the inbox is not applied, undone, retried or repaired: it stays as it is until the inbox is back. `adopt` never writes the known mark again. What takes from the inbox asks `InboxWritable` first, so no album is blamed. `RunAll` (`runall.go`) is the loop of every run that writes to many albums, audiobooks or originals: when it may, what ends it, when it is stopped. |
| `repos/` | The SQL, per topic, and the transaction. What a change writes (a picture, a text) is kept only until it is over, or until a newer preview takes its place (`contents.go`). |
| `db/` | Opening the database, migrations, backup (the copy has the fingerprints empty, taken anew from the files, and the jobs, which must not be done again; of the pictures to choose from only uploads and what a planned change shows, the rest can be searched again; no concerts and nothing of when they were asked, as Ticketmaster allows keeping them for a reasonable time only, only the places of MusicBrainz; the database a restore replaced stays whole, as the way back, with them). Each copy is checked and may go to a second folder too (`database_copy`), marked by the first copy: without the mark it counts as not mounted; `restore.go` puts one back, with the password and the tokens of the database it replaces (`access.go`); then nothing is taken in or fetched by itself until the owner says so (`resting`), downloads in line are paused, and a change that was at work in the copy is judged by the files (`services/change/restored.go`). |
| `files/` | The folders Kontor works in, and which paths leave them. Makes and removes the folders in `work/`, and nothing elsewhere (`work.go`). Opens a track to listen to without waiting for a drive that hangs, and says which formats browsers play (`tone.go`). |
| `files/scan/` | Reading the music folders: what lies there, tags, lengths, pictures, damage. `ends.go`: the one judgement of damage that listens to the end of an MP3 where the format cannot tell, through an `Ears` the caller hands in; the damage check of the music and the replacing of an album use it, each deciding what follows. `sniff.go`: the format by the first bytes (`model.Sniff`); TagLib goes by the name, so a misnamed file is read through a link with the right ending among the temporary files, unless less is read there than under its own name (hidden: it keeps the name). `subtitle.go`: SUBTITLE also from "©st3" of M4A, which `files/audio` reads and TagLib does not; tags of more than 1 MB (`audio.MaxTags`), or more than TagLib may take memory for (a limit of the fork), make a file unreadable. |
| `files/watch/` | Telling that something was written below a folder (inotify), not what; pacing the looks at an inbox by it (`Follow`). |
| `files/unzip/` | Reading an album packed as a ZIP (E-15): the names, what the files hold, and what is refused (password, damage, links, more than an album could hold). Writes nothing. |
| `files/audio/` | What writing tags must leave whole: the sound (hashed without the tags), the lists of people that ID3 keeps apart, and the tags of M4A that TagLib would damage. |
| `files/apply/` | The only code that writes in inbox, library and trash: carries out one step, or tells which state a step is in. From `work/` beside `kontor.yaml` (`RootWork`: the m4b joined from the files of a book, before its change) it only copies. In `backup` (`RootBackup`: originals of audiobooks) it only moves to the trash and back. Two marks tell it from an empty mount point: `.kontor-backup`, laid before the first step of a change that retires and kept for good, and `.kontor-open-<change>` while such a change is open. Without them nothing is taken back or gone on with. In the inbox it writes its mark, `.kontor-inbox`, beside that of the library, `.kontor-library`. For books it also removes tags other programs keep under a name that is written (`DropTwins`). Of books and music it removes an old subtitle in `©st3` once SUBTITLE is written or emptied (`drop.go`). In the folder of artist pictures (`RootArtists`, only if `artist_images` is set) it only writes pictures and moves them to the trash and back, directly in the folder, and never makes it (`artists.go`). |
| `drivers/` | The raw protocol of everything outside, one package each: MusicBrainz, the sources of lyrics (wrtag), Last.fm, ListenBrainz (similar artists, a "labs" address), Deezer (related artists), Ticketmaster (concerts), AcoustID, Discogs, Audnexus, Audible (its search, not documented); `coverart` (covers of books from Amazon's picture hosts and the Cover Art Archive; covers and disc pictures of albums from the latter and from Deezer by ISRC), Navidrome, Apprise, `outside` (how a service is asked: pace, bounded answer, no redirect to another host, no address in an error; what the simple ones share), `oidc` (the sign-in at an OpenID Connect provider, through go-oidc and x/oauth2); `beets` (its library.db, read only, for the move); local programs (ffmpeg, which also converts a track while it is listened to, at most two at once, and hears how loud a file ends, where an MP3 that does not say its length is judged for damage; keyfinder, fpcalc, rsync), all started through `program`, which hands them no key of the environment; `plugin` (start a plugin, speak JSON lines, stop it; `shelf.go`: unpack a package and put it in the place of the plugin, or back), `forge` (the releases of a repository at Gitea, GitHub or GitLab; the access goes to that host alone). |
| `match/` | Pure: assign files to the tracks of a release, score, decide "sure", give the reasons. |
| `paths/` | Pure: the rules of `kontor.yaml` + tags + the names already taken = path. No rule is built in. The language of a path is read here only: `blocks.go` takes it apart into blocks and back byte for byte, `section.go` writes changed rules into the section, keeping its comments. The music and audiobooks have fields of their own (`fields.go`, `books.go`). Also the kinds of album the page of the rules shows one of, with invented tags (`kinds.go`). |
| `plan/` | Pure: state now + state wanted = the steps of a change; the reverse of a change; conflicts. Also the owner's tag rules (keep, ignore, remove, genres: `genres.go`), and an audiobook as audiobookshelf reads it (`ReadBook`: tags = book; `Book`: one m4b comes in, its whole inbox folder goes to the trash; `Move`: a book goes to another folder of its library, with all that is in its own; `Retire`: an original in `backup` goes to the trash; `Swap`: new covers or an artist picture take the place of the old, which go to the trash; `Relocate`: the files of an album of the music move by the path rules; `Texts`: the lyric files beside tracks; `Remove`: an album that is there twice goes to the trash, all files of its folders, one change for all its discs; its trash folder is named `…-doubled`, by which the change and its undo are told, `model.Change.Removes`). |
| `checks/` | Pure: an album's files = its entry in the catalogue and its findings (incomplete, no cover, foreign files ...); and which fingerprints are of the same recording (`doubles.go`); which lossless files look made from lossy ones (`fake.go`); which files sound like another recording than tagged (`sound.go`); which folders are parts of one album (`parts.go`); which of two albums that hold the same stays (`twice.go`); why a replacement is not proven better and whole (`upgrade.go`). Which artists and albums the collection lacks (`similar.go`), which works of an artist are there by their title alone (`titled.go`), and which volumes of a series (`volumes.go`), and which concerts are one and near (`concerts.go`). Names written in several ways, and the tags a merge of them changes (`spelling.go`). |
| `lrc/` | Pure: read, check, shift and write lyric lines with times; what it does not know stays as it is. |
| `wrkit/` | Pure: what Kontor borrows from wrtag's calculations, in Kontor's own types (tags a release would write, similarity), and reading values from tags (a year, a track number), and comparing file names (without extension, case and Unicode form) and names of artists and albums (without case and signs), and how alike two spellings are (`pairs.go`). |
| `model/`, `settings/`, `i18n/`, `crypto/` | Types and names every block may use; `kontor.yaml`; texts; encryption of secrets. |
| `arch/` | The test that keeps the blocks apart. |
| `testkit/` | Help for tests: sample albums, a new empty database, a writer that fails at step n. |
| `demo/`, `scripts/qa*` | Tools of this repository, never delivered (`scripts/demo-guard.sh`): the program from source with invented data and fake outside services (`demo/start.sh`), and a session of it with a headless browser for test people (`scripts/qa-session.sh`). The program knows nothing of them. |
| `docs/` | The landing page, served by GitHub Pages: hand-written, Kante from the web, screenshots of the demo (`demo/shots.json`). Not part of the program or the image. |
| `plugins/` | The protocol plugins speak, as a description. Plugins are programs of their own; none is in this repository or the image (owner, 26.12.2026). |

## Layers

```
 cmd/kontor ─► web, command line
                │
             services ───────────────► match · paths · plan · checks
                │                      (pure: no disk, no network, no clock)
     ┌──────────┼────────────┐                     │
     ▼          ▼            ▼                     ▼
   repos      files       drivers ─────────────► wrkit ─► wrtag
     │     scan │ apply      │
     ▼          ▼            ▼
    db     music folders   network, programs, plugins
```

Every change to music files takes the same road, whatever asked for it (import, tag
edit, cover, lyrics, moving folders, undo):

```
 scan ─► state now ─┐
                    ├─► plan ─► change (steps, each with before and after)
 state wanted ──────┘             │ stored, shown as preview
                                  ▼
 one change at a time ─► check "before" still holds ─► per step: apply, mark done
                                  ▼
 one transaction: catalogue updated, change marked applied ─► tell Navidrome
```

- Each block uses only the blocks its arrow points to, plus `model`, `settings`,
  `i18n`. The drawing leaves out some ways (services to `wrkit`, `services/fetch` to
  `crypto`, `match` and `services/lyrics` to `lrc`); what each block may use exactly is
  the list in `internal/arch`. Nothing reaches up. `web` and the commands for the work never
  touch repos, files or drivers; both work through the services.
- `cmd/kontor` may use every block, as it wires them: mostly in `wire*.go`. Besides that it uses
  repos, files and drivers past the services only for what is about the program itself: copies of the database,
  `restore`, `rebuild`, the kept jobs, the pulse, the health page, the diagnosis report, the start of a
  plugin's sandbox.
- Besides `jobs`, `change`, `rounds` and `background` a service uses no other service, with these exceptions. The inbox
  uses `prepare`, and no other service does; `web` and the commands take the kinds of preview
  from it. `originals` may use `books`, `bookcare` both, and `albumcare` `library`, never the
  other way round.
- A page never waits for disk or network. What needs them is a run in the
  background, most in `jobs`; its result arrives as live progress.
- Only `services/change` writes through `files/apply`. `cmd/kontor` builds the writer and names
  its errors in the diagnosis report; `testkit` uses it for tests. No other code creates, moves, changes or
  deletes anything in inbox, library, trash, `backup` (there only to the trash and back,
  beside its marks) or the folder of artist pictures (`artist_images`, pictures only). A plugin is
  to write only into its own `data/` and, while it fetches, the staging folder of that download.
  Landlock holds it to that, with gaps before Linux 6.2; a kernel without it does not
  (`plugins/README.md`). Kontor says so in its log and on the page of the plugins.
- `files/apply` is to know four steps: copy, move, tags, side file. It never
  overwrites and never deletes a file; what must go is moved to the trash. Only folders
  it left empty are removed, except the lanes of the inbox. It never alters a file in
  place: it changes a copy and swaps it in. It refuses any path outside the configured
  folders, and everything while the read-only switch is on.
- A move is one rename. To another file system rsync copies the file, `cmd/kontor` hands that
  in; the copy is compared with the source and gets its place before the source goes.
  Only what the step itself set aside or copied is removed (`files/apply/cross.go`).
- Besides the steps, `files/apply` takes in a folder from the browser or from Downloads
  (`services/fetch`), through `services/change` too: only into the inbox, never over a folder
  that is there, and in one move once every file has come. That is no change: nothing was
  there to go back to, the trash takes it like any folder of the inbox. What broke off is
  removed.
- A change covers one album and is all or nothing; an import also moves the originals it
  copied from the inbox into the trash, a replacement the album it replaces. Everything it
  needs (cover image, lyrics, loudness) is fetched before the preview; applying needs no
  network.
- A topic says what it wants as a "state wanted"; only `plan` turns that into steps.
- An edit or an import that `files/apply` would refuse because of its format or an M4A tag is refused at the preview
  (`Fits`, which lets TagLib try on a copy without sound in the temporary folder of the system). What
  that does not look for is refused while writing, and the files stay as they were.
- A scan leaves out a folder it has no right to look into and goes on (`files/scan/list.go`,
  `ShutError`); any other error ends it, as it may be of the whole disk. The store keeps these
  folders (`model.Shut`) until a scan can read them. What the catalogue has of them stays, and
  who takes the catalogue for complete asks for them first: hints, moves, imports and downloads
  that start by themselves.
- Undo is a change like any other: the reverse steps, checked against the files as
  they are now. If a file is no longer exactly what the change wrote, it is refused.
  For a moved audiobook and its text the files alone decide; the history never refuses. It warns
  before (`repos.Newer`) and explains a refusal (`repos.Took`).
- Unfinished changes of a library are repaired before anything else may write in it; another
  library does not wait for that. One that cannot be repaired now blocks its own album only.
  A change that failed only goes back, also after a crash. The library, the inbox and `backup` carry a mark, so an
  empty mount point is not taken for them.
- Only `jobs` is to start background work; "Known deviations" says what else does. No run
  locks single folders: `services/change` carries out one change at a time, for all libraries,
  under one lock, which a scan holds too (of the audiobooks only while it looks at the folders). The list of runs is in `serve`
  (`cmd/kontor/main.go`).
- The pure blocks do no I/O and take the time as input. Folder names need to know which
  names are taken: the service reads that from `repos` and passes it in.
- An album is described by its tags. A MusicBrainz release is only a proposal for tags;
  an album from `bootleg` proposes its own tags. No block asks "is this a bootleg";
  a check that needs a MusicBrainz ID says so and is skipped without one.
- wrtag and TagLib are used only by `wrkit`, `files`, `drivers` and `testkit`. The finished import
  of wrtag (`ProcessDir`), its file operations, its path format and its addons are never used.
- A table is either catalogue (rebuilt at any time, from the files or by asking the
  services again) or record (the only copy: history, waiting place, rules, watch list,
  runs). Each migration says which.
- A name two blocks need (kind of run, setting, tag field, state) is a constant in
  `model` or `settings`, defined once. A name one block needs stays in that block.
- Secrets are stored encrypted through a `crypto.Vault` only; never in `kontor.yaml` or a log. No page shows one again.
- `internal/arch` proves this on each test run: a list says for every block what it
  may use, and a block missing from the list fails the test. Inside `cmd/kontor` wiring and
  commands share one package, so there the test cannot tell them apart.

## Where new things go

| Change | Touch |
|---|---|
| A new page or form | Route and template in `web/`, the logic in the service of its topic |
| A new kind of job | A row in `web/activitytexts.go` and `activity.job.*` in both catalogs, so the page of what runs can say it (a test finds one that lacks); a run that keeps count names in its row how far it is (`progress`, its method in `web/activity.go`) |
| A long list on a page | `cutList` in `web/paging.go`; if a service cuts it, `window` or `beside` there for the links |
| A search that filters while typed in | `data-typing` on its form and `{{template "typing"}}` after it; what follows from the text is a `data-part` (`static/typing.js`, which fetches by `kontorLive.get`) |
| A new address of the API | A route in `web/api.go`, with the right it needs, its answer type in `web/apidata.go` or beside its handler, both in `web/openapi.yaml` (a test compares them); a further write needs the owner's yes |
| A new error of a service that a page answers | Declared with its kind: `model.NotFound`, `BadInput` or `Unavailable`; the page needs no change. Without a kind it is a 500 |
| A new problem of an inbox folder that something is decided by | A kind in `model/folderproblem.go` with its words, set by the service that finds it (`services/inbox`); the words tell no kind, but a waiting retry (`retry.go`) and the page (`web/plain.go`) know them. Any other failure is `ProblemOther` with its text |
| A new error a page shows | A wording in `web/plain.go` (stored: a folder's problem, a change's note) or `web/plainpages.go`, `problem.*` in both catalogs, the error itself in `web/plain_test.go` or `plain_pages_test.go`; a test fails for any error without one, unless `neverShown` (`plain_source_test.go`) says why no page shows it. One of a driver has the sentence of its service, if it begins with its name (`arrivesFrom`) |
| Another source of tracks to listen to | Its service checks that the file is one it knows and returns `files.Listen`; a route in `web/hear.go` with `toneOf`; the page puts a queue into `data-queue`, and `data-play` (a track) or `data-cue` (a time in one) into its rows (`web/sounds.go`). A list that needs the disk is a fragment below `/ton/`, fetched by `data-load` |
| A new field of a book | `model.Book` and its `Clean`; a row in `bookFields` (`services/books`) and, if it is one text, in `textTags` (`plan`), else its rules there and in `ReadBook`, `BookTags`; `lateFields` (`repos`); the input in `web/bookform.go` and both templates, `arrival.data.field.*`; a column of the catalogue by a migration. Tests find a table that lacks it |
| A new key | Its handler in `static/keys.js`, its line in `web/keyhelp.go` (the list "?" opens and the inbox's), `DESIGN.md` |
| A new script of a page | Added listeners on `window` or `document` take `{ signal: window.pageSignal }`; a timer ends when its element is gone; what starts after a load hears `pageshow`; templates give its address the version by themselves (`assets.go`), a script that fetches another names it (`?v=`) |
| A page that renews itself | `static/live.js`: `kontorLive.poll` asks, `kontorLive.post` is how a script sends (once, with the limit, a sign-out thrown), `kontorLive.dirty` guards what was typed (a script whose change is on its way into a field marks it `data-unsaved`); a page that waits for a job says so with `await` (`parts.html`; a mark of its own gets `data-await` and `await-js`), and `await.js` swaps the page in once a wait is over (`kontorShow` in `swap.js`: only `#view`, the title, the numbers of the menu, the sign and the scan strips), folds and focus kept (a fold in a list needs an `id` or a `data-row`); never over a click or a form under way; a wait whose page goes with it names where to then (`data-await-gone`); the progress of a run (`data-scan`, `kontor.js`) asks by `poll` too, says in its strip that the server is away (`data-lost`) or the sign-in over (`data-out`), and does so at its end where its reload link leads somewhere. Both through `replacepage.js`, which also brings what is new (`data-news`) into view; `live-notes` (`parts.html`) say that the server is away or the sign-in over; a part of the inbox is a `data-inbox-part`, its template also in `inboxStamped` (`web/inboxlive.go`) |
| A new command | A case in `cmd/kontor/cli.go` and a line in its usage, the logic in the service of its topic; a way to show a result that pages need too goes into the service (a change: `change.View`) |
| A new kind of change to music files | A "state wanted" builder in `plan/` with a test, started through `services/change`. A further step needs the owner's yes |
| A new step while taking in an album (genres, key, loudness) | A driver that delivers the values, a field in the "state wanted", the call in `services/prepare` |
| Pictures to choose from (cover, disc, artist) | `services/library` (`pictures.go`, `covers.go`, `portraits.go`); what was found waits in `repos.Offers`, pages show that copy only |
| A new way that writes tags from MusicBrainz | It leaves out the fields `repos.Albums.Kept` names (protected by the owner), as the comparison in `services/library` and the replacing and completing in `services/prepare` do |
| Something done to many albums of the music at once | A run in `services/albumcare`, through `change.RunAll`; what one album needs stays in `services/library` |
| A new setting | A field in `settings/fields.go` with its page, its kind and whether it asks for the password; `setup.f.<path>` and `.hint` in both catalogs; its errors made with `fault` (`settings/fault.go`), which names the fields and the kind; the sentence `problem.set.<kind>`, and the words in `web/plainsettings.go` for where only they are left. A line in `reported` (`services/health/diagnosis_settings.go`): how much the diagnosis report tells of it, or that it is left out; a test fails without |
| A new health check | A function in `checks/`, its texts in both catalogs, a test; data that needs disk or network is gathered by `services/library` (the damage check is not yet in `services/health`) |
| A new outside service to show on `/gesundheit` | A constant in `model`, its fixed hosts in `cmd/kontor/outside.go`, `use` of `outsideServices` where it is wired (no setting turns it off: `noteBuiltIn`) and its place in `names` (`wireoutside.go`), its name in both catalogs; an address the settings do not check: `useWrong` and `health.misset.<name>` |
| Asking a service about many things in turn | What is due and the round are `services/rounds`; what a failure means and what is kept stay in the service of the topic |
| A further source of similar artists | A driver with `Similar`, a constant in `model`, added in `cmd/kontor` (`wireDiscover`), its host and name as for any outside service |
| Keeping the answers of an outside service | `repos.Kept.Answered` (from memory, else ask and keep); a driver names it as an interface of its own, as `drivers/lyrics` does |
| A new maintenance proposal | A kind in `model` (`HintKinds`), a case in `checks/hints.go` with a test, its texts in both catalogs; data it needs from the files is stored by the scan in `services/library` |
| A new maintenance proposal for audiobooks | A kind in `model` (`BookHintKinds`), a case in `services/bookcare/care.go` with a test, its texts in both catalogs; data it needs from the files is stored by the scan in `services/books`. It is there and not in `checks/`, which `services/bookcare` may not use |
| Another way for files to come in | `files/apply` (`Incoming`), reached through `change.Receive` (`ReceivePacked` for one packed file), the names checked in the service that takes them in (`services/inbox`: browser, for audiobooks too, into the folders `services/books` names; `services/fetch`: downloads); needs the owner's yes |
| A new service in `services/` | Its package, a line in `internal/arch`; a field in `app` and its wiring in `cmd/kontor/wire*.go`, for its pages a field in `web.Parts` |
| A new key of an outside service | Its variable in `wire.go` and `keyEnvs` there, read by `keys.Get`, never from the environment itself; `setup.key.<name>` and `.hint` in both catalogs |
| A new outside service or local program | A package in `drivers/` that returns Kontor's types (a service is asked through `drivers/outside`, a program started through `drivers/program`), a refused key and too many requests as `model.ErrKeyRefused` and `model.ErrTooMany` (but `ErrBusy` of MusicBrainz, which covers more, and the refused token of Discogs, which has its own words), wired in `cmd/kontor/wire*.go`, its environment variable named in `wire.go`; a secret through a `crypto.Vault` |
| A new folder rule | `kontor.yaml`, no code |
| A new field or function for rules | `paths/` with a test, and the list in `kontor.example.yaml`; its names `path.field.*` or `path.fn.*` in both catalogs (a test finds one that lacks); a function the builder shall offer as a setting, in `paths/blocks.go` |
| Another kind of Git server | A `Kind` in `drivers/forge`, its list of releases in `page` and `read`, `plugins.kind.<kind>` in both catalogs |
| A new plugin command | `drivers/plugin/`, the protocol version, the description in `plugins/` |
| Another library | An entry below `libraries` in `kontor.yaml` with its own `paths`, no code; `cmd/kontor` wires its `change.Service`. Its inbox is the folder of `auto` and of `preview` named like its own (`settings.Library.Inbox`, `PreviewInbox`), which `services/inbox` leaves alone but for what the owner uploads there. They share the inbox and one lock (in the music's trash), so none writes while the music is not there (`change.Service.Present`); what `repos.Changes` finds by a library folder is of one library, by an inbox folder of all |
| A new table or column | A migration in `db/migrations` marked catalogue or record, its functions in `repos/` |
| A new background run | The work in the service of its topic, its function in `cmd/kontor/jobs.go`, started by `serve` in `cmd/kontor/main.go`; a `model.Chore` noted around its work (`a.chores`, or an `OnPass` of the service), its words `activity.chore.*` and page (`web/activitytexts.go`), or in `chores_test.go` why not; a new queue is a field in `app` and a row in `cmd/kontor/queues.go`; what the owner asks for is a `jobs.Kind` of its service; to outlive a restart it gets `Data` and a `Resume` there that makes the same `Run` |
| A design element that is missing | Kante first, then here; no colour or font outside Kante |
| A new wrtag version | `go.mod`; only `wrkit`, `files`, `drivers` may need changes |

## Known deviations

- Phase 0 built only the first blocks. Missing: the topic `structure` under
  `services/`, and the step tags. The repeated search of the lane `prepare`
  is in `inbox`: it is the same search on a slower beat. The damage check of the library is in
  `library`, not yet moved to `health`.
- `jobs` is only a queue, one job after the other, in memory; what has data is also kept in the
  table `jobs`. A restart keeps what the owner
  asked for: of the inbox preview, store, store all, move, trash, split and search and the voiding
  of its previews; undo, retry, the writing of tags and pictures; the runs over many albums (a move
  by `repos/moves.go`), measuring loudness, searching and writing lyrics, renaming to the right endings; of the audiobooks preview,
  import, lane move, putting books right, taking it back and the runs over originals; of `watch`
  its requests. All else is lost. A kept job acts only on what was shown at the click: else it is
  dropped. The main one takes
  the owner's requests (preview, store, store all clean ones, move, trash, split, search, recheck,
  tag edit, undo, retry, reading a folder to assign it by hand, and of the page "Bei MusicBrainz eintragen" reading the files, asking
  whether it is there, asking Discogs). Not in it are the other runs: scan of the music and of each
  library of audiobooks, damage check, taking and comparing fingerprints, checking the tags against the sound, measuring where the highs of lossless files stop, comparing albums with MusicBrainz, backup, the measuring of
  `health` (after each look of the backup, or without it if that hangs), the count of a trash, the inbox watch of
  music and audiobooks, the look for new albums of the watched artists, telling Navidrome, the look for interrupted changes,
  the repair at the start (the music's for 10 s before the pages, then beside them) and asking the programs for their version for
  the diagnosis report (`askMachine`), the look for new plugins (`lookForPlugins`), beside which `services/supply` puts one in place in a goroutine of its own, and the regular report (`report`) are goroutines of `cmd/kontor`. Queues of their own have: `watch`, so its requests run while read-only and delay no
  import; the example of the path rules, whose queue also asks MusicBrainz for the release an album is
  compared with and works out anew, after changes, where the albums belong; the searches for pictures; the search for suggestions (`discover`, served while read-only, started by the quiet hours too); the search for concerts (`concerts`, likewise); the measuring of loudness (`albumcare`); the lyrics, with
  a further one for the search over many albums; and `books`, as joining takes long, with a further
  one for what it asks of Audible and MusicBrainz, one for what is put right on the shelf, one for the
  looks around the books (both used by `bookcare`) and one for the check of the originals (used by `originals`). Asking about series (`volumes`) has one, served while read-only and not kept over a restart. The count of the trashes (`history`) has one, served while read-only. The runs over many albums of the
  music (`services/albumcare`: changed tags, merged spellings, loudness, lyrics,
  moves by the path rules, taking them back) have one too: a preview in memory, then per album a
  change of its own that keeps the number of its run. A preview may be tried on its first albums
  (`sample.go`); what is left of it waits in memory, as the preview does. A move that was started is stored
  (`repos/moves.go`), so what is left of it survives a restart. The limit of requests to
  MusicBrainz (`musicbrainz.per_second`) holds per process.
- Two ask a service about many things in turn without `services/rounds`: the comparison with MusicBrainz
  (`services/library/revised.go`: an error only once it gave up) and the search of the inbox
  (`services/inbox/waiting.go`: a limit per pass and one of its own for failures).
- Of the books on the shelf `bookcare` puts right many at once only `desc.txt` and folders; fields and cover change one book at a time. A new cover takes the pictures out of the audio files: no step puts one in.
- Editing tags in the library has no step of its own: the file moves to the trash and a copy with the
  new tags takes its place (`plan.Edit`), so undo brings the very file back. The trash grows by the
  size of the files edited.
- A preview MusicBrainz was too busy for waits in `services/inbox` (`retry.go`) for a timer of its
  own, not in `jobs`, which has no later: a waiting job would count as busy and hold a place of
  the queue. The wait is kept in the table `jobs` under the name `again`; when it is over, the
  preview goes into the queue like a click, one retry at a time.
- An ask of the inbox whose turn comes while the inbox is away waits there too (`parked.go`, under
  the name `away`), as `jobs` cannot wait; the pass that finds the inbox queues it again.
- `services/fetch` runs plugins, searches and sign-ins itself, not through `jobs`: a download takes
  minutes, must be stopped alone and goes on after a restart, which the queue in memory cannot. It
  writes only below its staging folder until `services/change` takes the files into the inbox.
- Keys of other services may still come from the environment, where nothing seals them; then they go
  before those of `services/setup` and are only in memory (owner, 22.12.2026 and 01.01.2027).
