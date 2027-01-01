// Package plugin finds plugins and speaks with them: programs of their own,
// one process for each request, JSON lines over stdin and stdout.
// plugins/README.md describes the protocol. A plugin is shut in by Landlock
// (walls.go), and what it loads and answers is checked.
package plugin

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	// manifest is the file that makes a folder a plugin.
	manifest = "plugin.yaml"
	// dataFolder is the plugin's HOME, below its own folder.
	dataFolder = "data"
)

// limits say how long a plugin may take.
type limits struct {
	describe time.Duration
	ask      time.Duration // search and releases
	auth     time.Duration // the user has to type a code
	silence  time.Duration // fetch, between two lines
	stop     time.Duration // from SIGTERM to SIGKILL, and to exit after done
}

var defaults = limits{
	describe: 10 * time.Second,
	ask:      time.Minute,
	auth:     10 * time.Minute,
	silence:  5 * time.Minute,
	stop:     4 * time.Second, // below what a stop of Kontor waits (6 s)
}

// Plugin is one plugin folder.
type Plugin struct {
	// Name is the name of the folder.
	Name string

	dir     string
	command []string
	limits  limits
}

// Find reads the plugins below dir: every folder with a plugin.yaml. A broken
// one is named in the error, the others are returned all the same.
func Find(dir string) ([]Plugin, error) {
	// Program and HOME must hold in the plugin's working folder too.
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var found []Plugin
	var broken []error
	for _, entry := range entries {
		plugin, err := read(filepath.Join(dir, entry.Name()))
		// No plugin.yaml, or a plain file: not a plugin.
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			continue
		}
		if err != nil {
			broken = append(broken, fmt.Errorf("plugin %s: %w", entry.Name(), err))
			continue
		}
		found = append(found, plugin)
	}
	return found, errors.Join(broken...)
}

// maxManifest is far more than a command needs.
const maxManifest = 64 << 10

var errManifest = errors.New(manifest + " is too long")

// read reads the plugin.yaml of one folder, e.g. "command: [./run]".
func read(dir string) (Plugin, error) {
	file, err := os.Open(filepath.Join(dir, manifest))
	if err != nil {
		return Plugin{}, err
	}
	defer file.Close()
	text, err := io.ReadAll(io.LimitReader(file, maxManifest+1))
	if err != nil {
		return Plugin{}, err
	}
	if len(text) > maxManifest {
		return Plugin{}, errManifest
	}

	var content struct {
		Command []string `yaml:"command"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(text))
	decoder.KnownFields(true)
	if err := decoder.Decode(&content); err != nil {
		return Plugin{}, fmt.Errorf("%s: %w", manifest, err)
	}
	if len(content.Command) == 0 || content.Command[0] == "" {
		return Plugin{}, fmt.Errorf("%s: no command", manifest)
	}

	// A relative program lies in the plugin folder and must stay there.
	program := content.Command[0]
	if !filepath.IsAbs(program) {
		if !filepath.IsLocal(program) {
			return Plugin{}, fmt.Errorf("%s: %s leaves the plugin folder", manifest, program)
		}
		content.Command[0] = filepath.Join(dir, program)
	}
	return Plugin{Name: filepath.Base(dir), dir: dir, command: content.Command, limits: defaults}, nil
}
