package settings

import (
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
)

// report is off unless it says daily or weekly.
func TestReport(t *testing.T) {
	config := t.TempDir()
	const folders = "inbox: /a\nlibrary: /b\ntrash: /c\n"

	for line, want := range map[string]model.ReportEvery{"": "", "report: daily": model.ReportDaily, "report: weekly": model.ReportWeekly, "report: monthly": "bad"} {
		if err := os.WriteFile(filepath.Join(config, FileName), []byte(folders+line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		set, err := Load(config)
		if (err != nil) != (want == "bad") || err == nil && set.Report != want {
			t.Errorf("%q: %q, %v", line, set.Report, err)
		}
	}
}
