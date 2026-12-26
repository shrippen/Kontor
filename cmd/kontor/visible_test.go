package main

import (
	"bytes"
	"errors"
	"log"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// mainArgs makes the test program run main instead, with these arguments.
const mainArgs = "KONTOR_TEST_ARGS"

// TestMainAsProgram is not a test: program starts it to be kontor.
func TestMainAsProgram(t *testing.T) {
	args, ok := os.LookupEnv(mainArgs)
	if !ok {
		t.Skip("only as the child of program")
	}
	os.Args = append([]string{"kontor"}, strings.Split(args, "\x1f")...)
	main()
	os.Exit(0)
}

// program runs main as a process of its own and returns what it printed.
func program(t *testing.T, input string, args ...string) (string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	cmd := exec.Command(os.Args[0], "-test.run=^TestMainAsProgram$")
	cmd.Env = append(os.Environ(), mainArgs+"="+strings.Join(args, "\x1f"))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(input), &out, &errs
	if err := cmd.Run(); err != nil && !errors.As(err, new(*exec.ExitError)) {
		t.Fatal(err)
	}
	return out.String(), errs.String()
}

// Names of foreign folders and files neither steer the terminal nor forge a
// line of the output.
func TestForeignNamesDoNotSteer(t *testing.T) {
	const (
		folder = "new\x1b]0;x\x07\r\u009b\u202e\nchange 9 applied"
		note   = "n\nchange 8 applied.txt"
	)
	folders := testkit.Folders(t)
	testkit.Album(t, folders, folder, ".mp3", 1)
	if err := os.WriteFile(filepath.Join(folders[model.RootInbox], folder, note), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	config(t, folders, false)

	out, errs := program(t, "", "preview", folder)
	if strings.Contains(errs, "kontor:") || strings.ContainsAny(out, "\x1b\x07\r\u009b\u202e") || strings.Contains(out, "\nchange ") {
		t.Errorf("preview: %q, %q", out, errs)
	}
	if want := `new\x1b]0;x\x07\x0d\u009b\u202e\nchange 9 applied`; !strings.Contains(out, want) {
		t.Errorf("preview lacks %q: %q", want, out)
	}

	_, errs = program(t, "", "preview", "no\x1b[2J")
	if strings.Contains(errs, "\x1b") || !strings.Contains(errs, `no\x1b[2J`) {
		t.Errorf("error: %q", errs)
	}
}

// The prompt for the password comes through, and both lines are read.
func TestPasswordThroughMain(t *testing.T) {
	config(t, testkit.Folders(t), false)
	out, errs := program(t, "a long password 1\na long password 1\n", "password")
	if out != "New password: \nOnce more: \nPassword set.\n" || strings.Contains(errs, "kontor:") {
		t.Errorf("%q, %q", out, errs)
	}
}

// What serve logs needs no help: slog quotes what a terminal would obey.
func TestLogQuotesControls(t *testing.T) {
	var out bytes.Buffer
	before := log.Writer()
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(before) })

	name := "a\x1b\r\u009b\u202e\u2066\nb"
	slog.Error("scan", "folder", name, "err", errors.New(name))
	got := strings.TrimSuffix(out.String(), "\n")
	if strings.ContainsAny(got, "\x1b\r\u009b\u202e\u2066\n") || strings.Count(got, `a\x1b\r\u009b\u202e\u2066\nb`) != 2 {
		t.Errorf("%q", got)
	}
}

// A letter cut by two writes stays whole, bytes that are no UTF-8 show.
func TestVisibleWrites(t *testing.T) {
	const text = "a\tä€𝄞\x7f\u0085\u2028\u2029\u2069\xff\n\xe2\x82"
	const want = "a\tä€𝄞\\x7f\\u0085\\u2028\\u2029\\u2069\\xff\n\\xe2\\x82"
	for cut := range len(text) + 1 {
		var out bytes.Buffer
		w := &visible{out: &out}
		for _, part := range []string{text[:cut], text[cut:]} {
			if n, err := w.Write([]byte(part)); n != len(part) || err != nil {
				t.Fatal(n, err)
			}
		}
		if err := w.flush(); err != nil {
			t.Fatal(err)
		}
		if out.String() != want {
			t.Errorf("cut at %d: %q", cut, out.String())
		}
	}
}
