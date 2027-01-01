package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

// Settings saved on a page take effect with a restart. Should Kontor not start
// with them, no page is left to put them right, so the version before comes back:
//
//	TryOut ─► save ─► restart ─► Starting ─┬─ runs ──► Settle
//	                                      └─ fails ─► TakeBack ─► restart
//
// A start that ended without either, as after a crash, counts as failed, unless
// kontor.yaml was changed since: then that is tried.

// refusedExt is between the name of kontor.yaml and the time it was taken back.
const refusedExt = ".refused."

// trialName is the file beside kontor.yaml that tells of it.
const trialName = "kontor-trial.yaml"

// errNotStarted is why settings are taken back whose start ended without a word.
var errNotStarted = errors.New("the start with them ended without a word")

type trial struct {
	Before string `yaml:"before"`          // the version to go back to
	Tried  string `yaml:"tried,omitempty"` // the checksum of what Kontor started with
	Why    string `yaml:"why,omitempty"`   // they were taken back
}

// TryOut notes that kontor.yaml is new, and where the version before is. Saved
// again before anyone tried it, the way back stays the version that ran.
func TryOut(configDir, before string) error {
	on, err := readTrial(configDir)
	if err != nil {
		return err
	}
	if on.Before != "" && on.Tried == "" && on.Why == "" {
		return nil
	}
	return writeTrial(configDir, trial{Before: before})
}

// Starting tells whether the settings are on trial, and that they are being
// tried now. Those that were before are taken back.
func Starting(configDir string) (bool, error) {
	on, err := readTrial(configDir)
	if err != nil || on.Before == "" || on.Why != "" {
		return false, err
	}
	data, err := os.ReadFile(filepath.Join(configDir, FileName))
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(data)
	trying := hex.EncodeToString(sum[:])
	if on.Tried == trying {
		return false, TakeBack(configDir, errNotStarted)
	}
	on.Tried = trying
	return true, writeTrial(configDir, on)
}

// Settle ends the trial: Kontor runs with the settings.
func Settle(configDir string) error {
	if on, err := readTrial(configDir); err != nil || on.Before == "" || on.Why != "" {
		return err
	}
	return os.Remove(filepath.Join(configDir, trialName))
}

// TakeBack puts the version before in the place of kontor.yaml and keeps why.
// What it takes back stays beside it.
func TakeBack(configDir string, why error) error {
	on, err := readTrial(configDir)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(on.Before)
	if err != nil {
		return err
	}
	path, err := filepath.EvalSymlinks(filepath.Join(configDir, FileName))
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	refused, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := write(path+refusedExt+time.Now().Format(backupTime), refused, info.Mode()); err != nil {
		return err
	}
	if err := swapIn(path, data, info.Mode(), nil); err != nil {
		return err
	}
	on.Why = why.Error()
	return writeTrial(configDir, on)
}

// TakeBackTried is TakeBack if the settings are still on trial; false if not.
func TakeBackTried(configDir string, why error) (bool, error) {
	on, err := readTrial(configDir)
	if err != nil || on.Tried == "" || on.Why != "" {
		return false, err
	}
	return true, TakeBack(configDir, why)
}

// TakenBack is why the last saved settings were taken back, or "".
func TakenBack(configDir string) string {
	on, _ := readTrial(configDir)
	return on.Why
}

// Forget ends the word about settings taken back.
func Forget(configDir string) error {
	if TakenBack(configDir) == "" {
		return nil
	}
	return os.Remove(filepath.Join(configDir, trialName))
}

func readTrial(configDir string) (on trial, err error) {
	data, err := os.ReadFile(filepath.Join(configDir, trialName))
	if errors.Is(err, fs.ErrNotExist) {
		return on, nil
	}
	if err != nil {
		return on, err
	}
	return on, yaml.Unmarshal(data, &on)
}

func writeTrial(configDir string, on trial) error {
	data, err := yaml.Marshal(on)
	if err != nil {
		return err
	}
	return swapIn(filepath.Join(configDir, trialName), data, 0o600, nil)
}
