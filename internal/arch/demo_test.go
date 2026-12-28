package arch

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The demo and the QA tools never reach the image or the program.
func TestDemoStaysOut(t *testing.T) {
	lookAtWhatGuardReads(t)
	out, err := exec.Command("bash", "../../scripts/demo-guard.sh").CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// lookAtWhatGuardReads stats what the guard reads: the test cache knows nothing
// of what a program reads, and would keep an old answer.
func lookAtWhatGuardReads(t *testing.T) {
	t.Helper()
	for _, root := range []string{"../../Dockerfile", "../../scripts/demo-guard.sh", "../../cmd", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			_, err = os.Stat(path)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// The guard sees every way a Dockerfile takes files in, also over several lines.
func TestDemoGuardSees(t *testing.T) {
	guard, err := os.ReadFile("../../scripts/demo-guard.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, dockerfile string
		passes           bool
	}{
		{"plain", "RUN go build \\\n    ./cmd/kontor\n", true},
		{"more", "COPY demo ./demo\n", false},
		{"continued", "COPY cmd \\\n    demo \\\n    ./\n", false},
		{"comment between", "COPY \\\n# why\n\n    demo ./demo\n", false},
		{"word cut", "CO\\\nPY demo ./demo\n", false},
		{"bind", "RUN --mount=type=bind,target=/x true\n", false},
		{"mount without type", "RUN --mount=source=demo,target=/x true\n", false},
		{"another escape", "# escape=`\nCOPY cmd `\n    demo ./\n", false},
		{"mount on the next line", "RUN \\\n    --mount=target=/x true\n", false},
	} {
		root := t.TempDir()
		for name, data := range map[string]string{"scripts/demo-guard.sh": string(guard), "Dockerfile": "COPY cmd ./cmd\n" + c.dockerfile,
			"cmd/a": "", "internal/a": ""} {
			path := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, err := exec.Command("bash", filepath.Join(root, "scripts/demo-guard.sh")).CombinedOutput()
		if (err == nil) != c.passes {
			t.Errorf("%s: %v\n%s", c.name, err, out)
		}
	}
}
