package inbox

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// Rows as earlier builds wrote them: the database may hold some.

// since is the stamp of the folder as such a row has it.
func (w *waitWorld) since(t *testing.T, folder string) (stamp, searched, problem string) {
	t.Helper()
	found, err := w.matches.All()
	must(t, err)
	f := found[folder]
	changed, err := json.Marshal(f.Changed)
	must(t, err)
	at, err := json.Marshal(f.Searched)
	must(t, err)
	return fmt.Sprintf(`{"changed":%s,"files":%d,"bytes":%d}`, changed, f.Files, f.Bytes),
		string(at), base64.StdEncoding.EncodeToString([]byte(f.Problem.String()))
}

func TestOldRowOfAsk(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	since, _, _ := w.since(t, "preview/Fog")

	_, err := repos.NewJobs(w.db).Add(keptQueue, string(askMove), "preview/Fog", []byte(`{"lane":"prepare","since":`+since+`}`))
	must(t, err)
	w.restarted(t)

	movedTo("prepare/Fog/01.flac")(t, w)
}

// The stamp of such a row is read too: a folder that changed since stays.
func TestOldRowOfChanged(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	since, _, _ := w.since(t, "preview/Fog")
	was := strings.Replace(since, `"files":`, `"files":1`, 1) // 1 is 11

	_, err := repos.NewJobs(w.db).Add(keptQueue, string(askMove), "preview/Fog", []byte(`{"lane":"prepare","since":`+was+`}`))
	must(t, err)
	w.restarted(t)

	if _, err := os.Stat(filepath.Join(w.folders[model.RootInbox], "preview/Fog/01.flac")); err != nil {
		t.Error("moved:", err)
	}
}

func TestOldRowOfRetry(t *testing.T) {
	w := fogWorld(t, fog, true)
	since, searched, problem := w.since(t, fog)
	now := time.Now().Round(0)
	at, err := json.Marshal(now.Add(time.Hour))
	must(t, err)

	row := fmt.Sprintf(`{"release":%q,"since":%s,"searched":%s,"problem":%q,"try":2,"at":%s}`, foggy, since, searched, problem, at)
	_, err = repos.NewJobs(w.db).Add(retryQueue, string(askPreview), fog, []byte(row))
	must(t, err)
	r := w.starting(t, now)

	r.waits(t, fog, 2, time.Hour)
}
