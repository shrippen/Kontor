package health

import (
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// secret is in every word of the user's in these tests.
const secret = "Zzgeheim"

// fill puts the secret into every string below v, and one entry into each list
// and map, so that a setting added later holds it too.
func fill(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(secret)
	case reflect.Int, reflect.Int64:
		v.SetInt(7)
	case reflect.Float64:
		v.SetFloat(7)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0))
	case reflect.Map:
		key, value := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(key)
		fill(value)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(key, value)
	case reflect.Interface:
		if v.Type() == reflect.TypeFor[error]() {
			v.Set(reflect.ValueOf(errors.New(secret)))
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fill(v.Field(i))
			}
		}
	}
}

// fillTables puts one row into every table, the secret in every text.
func fillTables(t *testing.T, d *sql.DB) {
	t.Helper()
	d.SetMaxOpenConns(1)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := d.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec("PRAGMA foreign_keys = off")
	exec("PRAGMA ignore_check_constraints = on")

	columns := map[string][]any{} // the values of each table
	names := map[string][]string{}
	rows, err := d.Query(`SELECT m.name, p.name, p.type FROM sqlite_master m JOIN pragma_table_info(m.name) p
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var table, column, kind string
		if err := rows.Scan(&table, &column, &kind); err != nil {
			t.Fatal(err)
		}
		var value any = 1
		if strings.EqualFold(kind, "TEXT") || strings.EqualFold(kind, "BLOB") {
			value = secret
		}
		names[table], columns[table] = append(names[table], column), append(columns[table], value)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatal(err)
	}
	for table, values := range columns {
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(values)), ", ")
		exec(fmt.Sprintf(`INSERT OR REPLACE INTO %s ("%s") VALUES (%s)`, table, strings.Join(names[table], `", "`), marks), values...)
	}
}

// secretWorld has the secret in settings, database, folders and errors.
func secretWorld(t *testing.T) *Service {
	t.Helper()
	d := testkit.Database(t)
	fillTables(t, d)
	store := repos.NewHealth(d)
	now := time.Date(2026, 12, 27, 12, 34, 56, 0, time.UTC)

	// Changes that failed, with a known error among private words.
	note := "rename /music/" + secret + ": no space left on device"
	if _, err := d.Exec(`INSERT INTO changes (kind, title, folder, state, note, created) VALUES
		('import', ?1, ?1, 'failed', ?2, ?3), ('import', ?1, ?1, 'stuck', ?1, ?3)`, secret, note, now.Unix()); err != nil {
		t.Fatal(err)
	}

	var places []Place
	for _, kind := range []PlaceKind{KindLibrary, KindTrash, KindConfig} {
		places = append(places, Place{Kind: kind, Library: secret, Path: "/mnt/" + secret + "/" + string(kind)})
	}
	service := New(Parts{Store: store, Places: places, Libraries: []string{secret},
		Outside: []model.OutsideService{model.ServiceMusicBrainz}, From: Sources{
			Shut: func(string) (model.Shut, error) { return model.Shut{secret}, nil },
			Damaged: func() (map[string][]model.Damaged, error) {
				return map[string][]model.Damaged{secret: {{File: secret}}}, nil
			},
			NotOver: func() (model.NotOver, error) { return model.NotOver{Count: 1, Oldest: 1}, nil },
			Failed:  func() (map[string]model.NotOver, error) { return map[string]model.NotOver{secret: {Count: 1}}, nil },
			Backup:  func() (time.Time, error) { return now, nil },
		}})
	service.now = func() time.Time { return now }

	for _, name := range []string{"library/" + secret, "trash/" + secret} {
		if err := store.SetPlaces([]model.HealthPlace{{Name: name, State: model.PlaceOK, Disk: 1, Free: 123_456_000_000}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetNote(shutPrefix+"trash/"+secret, 7); err != nil {
		t.Fatal(err)
	}
	service.Scanned(model.HealthScan{Library: secret, Items: 3}, errors.New("cannot read /music/"+secret+": permission denied"))
	service.Heard(model.ServiceMusicBrainz, model.OutsideStatus, 503)

	set := settings.Settings{}
	fill(reflect.ValueOf(&set).Elem())
	// As cmd/kontor could hand them in, with a field added later, too.
	var machine Machine
	var job Job
	fill(reflect.ValueOf(&machine).Elem())
	fill(reflect.ValueOf(&job).Elem())
	broke := job
	broke.State = JobFailed

	service.UseDiagnosis(Diagnosis{Version: "1.2.3", Settings: set, Env: map[string]bool{"KONTOR_LASTFM_KEY": true}, Keys: map[string]string{"KONTOR_DISCOGS_TOKEN": "store"},
		Machine: func() (Machine, bool) {
			return Machine{Container: machine.Container, Programs: append(machine.Programs, []Program{
				{Name: "ffmpeg", State: ProgramPresent, Says: "ffmpeg version 6.1.1 built by " + secret},
				{Name: "fpcalc", State: ProgramPresent, Says: secret},
				{Name: "rsync", State: ProgramMissing},
			}...)}, true
		},
		Jobs: func() []Job {
			return []Job{job, broke, {Kind: "inbox.store", State: JobRunning},
				{Kind: "inbox.store", State: JobFailed, Err: fmt.Errorf("open %s: %w", secret, syscall.ENOSPC)},
				{Kind: "fix", State: JobFailed, Err: errors.New(secret)}}
		}})
	return service
}

// Nothing of the user's is in the report, whatever it is in.
func TestDiagnoseTellsNoSecrets(t *testing.T) {
	text, err := secretWorld(t).Diagnose()
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(text), "\n") {
		if strings.Contains(strings.ToLower(line), strings.ToLower(secret)) {
			t.Errorf("line %d: %s", i+1, line)
		}
	}

	// It is not empty for all that.
	for _, want := range []string{"version: 1.2.3", "container: true", "ffmpeg: 6.1.1", "fpcalc: present", "rsync: missing",
		"shut: 7", "inbox: set", "read_only: true", "KONTOR_LASTFM_KEY: true", "library: audiobooks 1", "error: no space left on device",
		"error: unknown", "kind: other", "kind: inbox.store", "other: other", "syscall.Errno: no space left on device", "scan_error: permission denied", "status: 503",
		`"2026-12-27T12:00:00Z"`, "albums: 1", "warnings:"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("no %q", want)
		}
	}
}

// Every setting is either in the report or left out on purpose: a new one fails
// here until somebody says which.
func TestDiagnosisKnowsAllSettings(t *testing.T) {
	seen := map[string]bool{}
	var walk func(reflect.Type, string)
	walk = func(of reflect.Type, prefix string) {
		for i := range of.NumField() {
			field := of.Field(i)
			if !field.IsExported() {
				continue
			}
			path, inner := prefix+field.Name, field.Type
			found, listed := reported[path]
			seen[path] = listed
			switch {
			case listed && found.how == each:
				walk(inner.Elem(), path+".")
			case listed:
			case inner.Kind() == reflect.Struct:
				walk(inner, path+".")
			default:
				t.Errorf("settings.Settings.%s is neither in the diagnosis report nor left out: see reported", path)
			}
		}
	}
	walk(reflect.TypeFor[settings.Settings](), "")

	for path := range reported {
		if !seen[path] {
			t.Errorf("reported names %s, which is no setting", path)
		}
	}
}

// Free space is told roughly.
func TestRounded(t *testing.T) {
	const gb = 1000 * 1000 * 1000
	for bytes, want := range map[int64]int64{0: 0, 7 * gb: 7, 99 * gb: 99, 123 * gb: 120, 4567 * gb: 4600} {
		if got := rounded(bytes); got != want {
			t.Errorf("%d: %d, want %d", bytes, got, want)
		}
	}
}

// A service whose address is none is named so, without the address.
func TestDiagnoseTellsMisset(t *testing.T) {
	service := secretWorld(t)
	service.parts.Outside = append(service.parts.Outside, model.ServiceNotify)
	service.parts.Misset = []model.OutsideService{model.ServiceNotify}

	text, err := service.Diagnose()
	if err != nil {
		t.Fatal(err)
	}
	_, notify, _ := strings.Cut(string(text), "service: notify")
	if !strings.Contains(notify, "misset: true") || strings.Count(string(text), "misset:") != 1 {
		t.Errorf("notify is not named as misset alone:\n%s", text)
	}
}
