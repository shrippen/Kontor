package arch

import (
	"os/exec"
	"testing"
)

// The demo and the QA tools never reach the image or the program.
func TestDemoStaysOut(t *testing.T) {
	out, err := exec.Command("bash", "../../scripts/demo-guard.sh").CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
