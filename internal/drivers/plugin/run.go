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
)

var (
	errTooSlow = errors.New("took too long")
	errTooLong = errors.New("a line is too long")
	errNoDone  = errors.New("ended without done")
	errPlugin  = errors.New("the plugin reports")
)

// Known is the fixed error of this package that err is or wraps, nil if it
// is none: its words are Kontor's own, nothing of a plugin or a request is in
// them. "plugin x fetch: ended without done; stderr: …" -> "ended without done".
func Known(err error) error {
	// Not errPlugin: what counts there is the plugin's text.
	for _, known := range []error{errTooSlow, errTooLong, errNoDone, errVersion, errTooMany, errNoResult, ErrOdd} {
		if errors.Is(err, known) {
			return known
		}
	}
	return nil
}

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
			r.rest = nil // or its start would be read as the last line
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
	line.Done, line.Error = given(line.Done), given(line.Error)
	line.Prompt, line.Progress = given(line.Prompt), given(line.Progress)
	if line.Done != nil || line.Error != nil {
		r.last = &line
		r.ended()
		return
	}
	if r.seen != nil {
		r.seen(line)
	}
}

// given is the value of a field; null is as good as no field.
func given(value json.RawMessage) json.RawMessage {
	if string(value) == "null" {
		return nil
	}
	return value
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

// run starts the plugin for one request and puts what came with done into
// into.
func (p Plugin) run(ctx context.Context, ask request, seen func(reply), into any) error {
	ask.ID = strconv.FormatUint(requests.Add(1), 10)
	line, err := json.Marshal(ask)
	if err != nil {
		return err
	}
	data := filepath.Join(p.dir, dataFolder)
	if err := os.MkdirAll(data, 0o700); err != nil {
		return fmt.Errorf("plugin %s: %w", p.Name, err)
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
	said := &tail{size: maxErrors + secrets.longest()}

	cmd := p.process(running, data, ask.Dir)
	cmd.Stdin = bytes.NewReader(append(line, '\n'))
	cmd.Stdout, cmd.Stderr = out, said
	exit := cmd.Start()
	if exit == nil {
		exit = cmd.Wait()
		// Of the plugin only a child with a session of its own outlives this.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	// The last line may lack its newline.
	out.read(out.rest)

	done, err := out.result(cmp.Or(ctx.Err(), context.Cause(running)), exit, secrets)
	if err == nil && into != nil {
		if unfit := json.Unmarshal(done, into); unfit != nil {
			// It may quote what the plugin sent.
			return fmt.Errorf("plugin %s %s: the answer does not fit: %s", p.Name, ask.Cmd, secrets.hide(unfit.Error(), 0))
		}
	}
	if err != nil {
		return p.report(ask.Cmd, err, said.text, secrets)
	}
	return nil
}

// process is the plugin as a command: its own group, an environment with
// nothing of Kontor's in it, its folder to work in, shut in by a sandbox.
// load is the folder a fetch loads into, else "".
func (p Plugin) process(ctx context.Context, home, load string) *exec.Cmd {
	self, err := os.Executable()
	// The sandbox would start a missing program only to fail: say it here.
	if err == nil {
		_, err = exec.LookPath(p.command[0])
	}
	if !confined {
		err = errNoHook
	}
	ask := order{dir: p.dir, data: home, load: load, command: p.command}
	cmd := exec.CommandContext(ctx, self, ask.args()...)
	cmd.Err = err // Start returns it
	cmd.Dir = p.dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "TMPDIR=" + home}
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
func (r *reader) result(stopped, exit error, secrets secrets) (json.RawMessage, error) {
	switch {
	case r.last != nil && r.last.Error != nil:
		var text string
		if json.Unmarshal(r.last.Error, &text) != nil {
			text = string(r.last.Error)
		}
		return nil, fmt.Errorf("%w: %s", errPlugin, secrets.hide(text, 0))
	case r.last != nil:
		return r.last.Done, nil
	case stopped != nil:
		return nil, stopped
	case exit != nil:
		return nil, fmt.Errorf("%w: %w", errNoDone, exit)
	}
	return nil, errNoDone
}

// report names the plugin, the command and the end of its stderr.
func (p Plugin) report(cmd Capability, err error, said []byte, secrets secrets) error {
	from := 0
	if len(said) > maxErrors {
		from = len(said) - maxErrors
	}
	shown := strings.TrimSpace(secrets.hide(string(said), from))
	if shown == "" {
		return fmt.Errorf("plugin %s %s: %w", p.Name, cmd, err)
	}
	return fmt.Errorf("plugin %s %s: %w; stderr: %s", p.Name, cmd, err, shown)
}
