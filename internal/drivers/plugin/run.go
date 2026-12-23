package plugin

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

//	Kontor ── one line, EOF ──► stdin  ┐
//	Kontor ◄── lines ────────── stdout ├ plugin and its children: one process group
//	Kontor ◄── last 4 KB ────── stderr ┘
//
//	cancel, time limit, line too long, no exit after done:
//	SIGTERM to the group ── stop ──► SIGKILL

const (
	maxLine   = 1 << 20
	maxErrors = 4 << 10
	// hidden stands for a secret in an error.
	hidden = "***"
)

var (
	errTooSlow = errors.New("took too long")
	errTooLong = errors.New("a line is too long")
	errNoDone  = errors.New("ended without done")
	errPlugin  = errors.New("the plugin reports")
)

// requests numbers them, so that each has its own id.
var requests atomic.Uint64

// reply is one line of a plugin.
type reply struct {
	ID       string          `json:"id"`
	Done     json.RawMessage `json:"done"`
	Error    json.RawMessage `json:"error"`
	Progress json.RawMessage `json:"progress"`
	Prompt   json.RawMessage `json:"prompt"`
}

// reader splits stdout into lines and keeps the one that ends the request.
type reader struct {
	id    string
	rest  []byte
	last  *reply
	seen  func(reply) // lines before the end, may be nil
	alive func()      // every line
	ended func()      // done or error came
	fail  context.CancelCauseFunc
}

func (r *reader) Write(data []byte) (int, error) {
	r.rest = append(r.rest, data...)
	for {
		line, rest, whole := bytes.Cut(r.rest, []byte("\n"))
		if len(line) > maxLine {
			r.fail(errTooLong)
			return 0, errTooLong
		}
		if !whole {
			return len(data), nil
		}
		r.read(line)
		r.rest = rest
	}
}

// read takes a line of this request; other ids and what it does not know are
// passed over, so that a newer plugin still works.
func (r *reader) read(text []byte) {
	if r.last != nil {
		return
	}
	r.alive()

	var line reply
	if json.Unmarshal(text, &line) != nil || line.ID != r.id {
		return
	}
	if line.Done != nil || line.Error != nil {
		r.last = &line
		r.ended()
		return
	}
	if r.seen != nil {
		r.seen(line)
	}
}

// tail keeps the end of what is written to it.
type tail struct {
	size int
	text []byte
}

func (t *tail) Write(data []byte) (int, error) {
	t.text = append(t.text, data...)
	if over := len(t.text) - t.size; over > 0 {
		t.text = t.text[over:]
	}
	return len(data), nil
}

// run starts the plugin for one request and returns what came with done.
func (p Plugin) run(ctx context.Context, ask request, seen func(reply)) (json.RawMessage, error) {
	ask.ID = strconv.FormatUint(requests.Add(1), 10)
	line, err := json.Marshal(ask)
	if err != nil {
		return nil, err
	}
	data := filepath.Join(p.dir, dataFolder)
	if err := os.MkdirAll(data, 0o700); err != nil {
		return nil, fmt.Errorf("plugin %s: %w", p.Name, err)
	}

	running, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	limit := p.limit(ask.Cmd)
	timer := time.AfterFunc(limit, func() { cancel(errTooSlow) })
	defer timer.Stop()

	out := &reader{id: ask.ID, seen: seen, fail: cancel, ended: func() { timer.Reset(p.limits.stop) }}
	out.alive = func() {
		// A download may take hours, as long as it says something.
		if ask.Cmd == CanFetch {
			timer.Reset(limit)
		}
	}
	// Longer than what is shown, so that no secret is cut in half and missed.
	secrets := secretsOf(ask.Access)
	said := &tail{size: maxErrors}
	if len(secrets) > 0 {
		said.size += len(secrets[0])
	}

	cmd := p.process(running, data)
	cmd.Stdin = bytes.NewReader(append(line, '\n'))
	cmd.Stdout, cmd.Stderr = out, said
	exit := cmd.Start()
	if exit == nil {
		exit = cmd.Wait()
		// Nothing of the plugin outlives its request.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	// The last line may lack its newline.
	out.read(out.rest)

	done, err := out.result(cmp.Or(ctx.Err(), context.Cause(running)), exit)
	if err != nil {
		return nil, p.report(ask.Cmd, err, said.text, secrets)
	}
	return done, nil
}

// process is the plugin as a command: its own group, an environment with
// nothing of Kontor's in it, its folder to work in.
func (p Plugin) process(ctx context.Context, home string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, p.command[0], p.command[1:]...)
	cmd.Dir = p.dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home}
	if lang, set := os.LookupEnv("LANG"); set {
		cmd.Env = append(cmd.Env, "LANG="+lang)
	}

	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	// Then the program is killed and its output closed, even if a child
	// still holds it.
	cmd.WaitDelay = p.limits.stop
	return cmd
}

// limit is the time a command has.
func (p Plugin) limit(cmd Capability) time.Duration {
	switch cmd {
	case describe:
		return p.limits.describe
	case CanAuth:
		return p.limits.auth
	case CanFetch:
		return p.limits.silence
	}
	return p.limits.ask
}

// result says how the request ended. An answer counts even if the plugin
// failed afterwards; without one it is an error, also with exit status 0.
func (r *reader) result(stopped, exit error) (json.RawMessage, error) {
	switch {
	case r.last != nil && r.last.Error != nil:
		var text string
		if json.Unmarshal(r.last.Error, &text) != nil {
			text = string(r.last.Error)
		}
		return nil, fmt.Errorf("%w: %s", errPlugin, text)
	case r.last != nil:
		return r.last.Done, nil
	case stopped != nil:
		return nil, stopped
	case exit != nil:
		return nil, fmt.Errorf("%w: %w", errNoDone, exit)
	}
	return nil, errNoDone
}

// failure is an error with the secrets taken out of its text.
type failure struct {
	text  string
	cause error
}

func (f failure) Error() string { return f.text }

func (f failure) Unwrap() error { return f.cause }

// report names the plugin, the command and the end of its stderr.
func (p Plugin) report(cmd Capability, err error, said []byte, secrets []string) error {
	hide := func(text string) string {
		for _, secret := range secrets {
			text = strings.ReplaceAll(text, secret, hidden)
		}
		return text
	}

	text := fmt.Sprintf("plugin %s %s: %s", p.Name, cmd, hide(err.Error()))
	shown := hide(string(said))
	shown = strings.TrimSpace(shown[max(0, len(shown)-maxErrors):])
	if shown != "" {
		text += "; stderr: " + shown
	}
	return failure{text: text, cause: err}
}

// secretsOf lists the session and the settings, longest first, as they are
// and as they look inside JSON.
func secretsOf(access Access) []string {
	values := []string{access.Session}
	for _, value := range access.Settings {
		values = append(values, value)
	}

	var secrets []string
	for _, value := range values {
		if value == "" {
			continue
		}
		quoted, _ := json.Marshal(value)
		secrets = append(secrets, value, string(quoted[1:len(quoted)-1]))
	}
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	return secrets
}
