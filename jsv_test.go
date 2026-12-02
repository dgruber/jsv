package jsv

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

// TestReadCommandLongLine checks that a line longer than the 4096 byte
// buffer of a default bufio.Reader is returned in one piece.
func TestReadCommandLongLine(t *testing.T) {
	value := strings.Repeat("x", 30000)
	r := bufio.NewReader(strings.NewReader("PARAM foo " + value + "\nQUIT\n"))

	line, err := readCommand(r)
	if err != nil {
		t.Fatalf("readCommand returned error %v", err)
	}
	if line != "PARAM foo "+value {
		t.Fatalf("readCommand returned %d bytes, expected %d", len(line), len("PARAM foo ")+len(value))
	}
	line, err = readCommand(r)
	if err != nil || line != "QUIT" {
		t.Fatalf("second readCommand returned %q, %v; expected \"QUIT\", nil", line, err)
	}
	if _, err = readCommand(r); err != io.EOF {
		t.Fatalf("readCommand at the end of input returned %v, expected io.EOF", err)
	}
}

// TestReadCommandLineEndings checks that CR LF is stripped and that a last
// line without a line break is still returned.
func TestReadCommandLineEndings(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("START\r\nQUIT"))

	if line, err := readCommand(r); err != nil || line != "START" {
		t.Fatalf("readCommand returned %q, %v; expected \"START\", nil", line, err)
	}
	if line, err := readCommand(r); err != nil || line != "QUIT" {
		t.Fatalf("readCommand returned %q, %v; expected \"QUIT\", nil", line, err)
	}
}

// TestRunLongParamAndEnv runs the protocol loop with a PARAM and an ENV
// value longer than 4096 bytes. Before the fix Run() stopped reading at the
// first such line, so the JSV never answered BEGIN and the client reported
// that the JSV was not ready for send.
func TestRunLongParamAndEnv(t *testing.T) {
	param := strings.Repeat("p", 5000)
	env := strings.Repeat("e", 30000)
	input := "START\n" +
		"PARAM CLIENT qsub\n" +
		"PARAM ac " + param + "\n" +
		"ENV ADD LONG_VAR " + env + "\n" +
		"BEGIN\n" +
		"QUIT\n"

	var output bytes.Buffer
	in = bufio.NewReader(strings.NewReader(input))
	out = bufio.NewWriter(&output)
	state = initialized

	var gotParam, gotEnv string
	verified := false
	Run(true, func() {
		verified = true
		gotParam, _ = GetParam("ac")
		gotEnv, _ = GetEnv("LONG_VAR")
		Accept("")
	}, nil)

	if !verified {
		t.Fatalf("the verification function was not called, output: %q", output.String())
	}
	if gotParam != param {
		t.Errorf("PARAM ac has %d bytes, expected %d", len(gotParam), len(param))
	}
	if gotEnv != env {
		t.Errorf("ENV LONG_VAR has %d bytes, expected %d", len(gotEnv), len(env))
	}
	if !strings.Contains(output.String(), "RESULT STATE ACCEPT") {
		t.Errorf("no RESULT STATE ACCEPT in the output: %q", output.String())
	}
}

// TestSubParams checks the sub-parameter functions on lists with brackets
// and on names that are part of other names (CS-3320).
func TestSubParams(t *testing.T) {
	var output bytes.Buffer
	out = bufio.NewWriter(&output)

	commandList = map[string]string{"l_hard": "gpu=4[id=a,b],h_mem=1,mem=1,arch=lx|],h_vmem=1G"}

	if v, ok := SubGetParam("l_hard", "gpu"); !ok || v != "4[id=a,b]" {
		t.Errorf("gpu is %q (%v), expected 4[id=a,b]", v, ok)
	}
	if _, ok := SubGetParam("l_hard", "b]"); ok {
		t.Errorf("a piece of the resource map was taken for a sub parameter")
	}
	if v, ok := SubGetParam("l_hard", "h_vmem"); !ok || v != "1G" {
		t.Errorf("h_vmem behind an unmatched ] is %q (%v), expected 1G", v, ok)
	}

	SubAddParam("l_hard", "mem", "2")
	if got, _ := GetParam("l_hard"); got != "gpu=4[id=a,b],h_mem=1,mem=2,arch=lx|],h_vmem=1G" {
		t.Errorf("changing mem gave %q", got)
	}
	SubDelParam("l_hard", "mem")
	if got, _ := GetParam("l_hard"); got != "gpu=4[id=a,b],h_mem=1,arch=lx|],h_vmem=1G" {
		t.Errorf("deleting mem gave %q", got)
	}
	SubAddParam("l_hard", "h_rt", "100")
	if got, _ := GetParam("l_hard"); got != "gpu=4[id=a,b],h_mem=1,arch=lx|],h_vmem=1G,h_rt=100" {
		t.Errorf("adding h_rt gave %q", got)
	}
}

// TestLogfileSafe checks that logging creates a private file, appends both
// parts of a log line and never writes through a symbolic link.
func TestLogfileSafe(t *testing.T) {
	dir := t.TempDir()
	run := func(logfile string) {
		Logfile = logfile
		LoggingEnabled = true
		log = nil
		var output bytes.Buffer
		in = bufio.NewReader(strings.NewReader("START\nBEGIN\nQUIT\n"))
		out = bufio.NewWriter(&output)
		state = initialized
		Run(true, func() { Accept("") }, nil)
		LoggingEnabled = false
	}

	run(dir + "/jsv.log")
	st, err := os.Stat(dir + "/jsv.log")
	if err != nil {
		t.Fatalf("no log file: %v", err)
	}
	if st.Mode().Perm() != 0600 {
		t.Errorf("the log file has mode %o, expected 600", st.Mode().Perm())
	}
	content, _ := os.ReadFile(dir + "/jsv.log")
	if !strings.Contains(string(content), "<<< RESULT STATE ACCEPT") {
		t.Errorf("the log lacks the sent RESULT line: %q", content)
	}

	if err := os.Symlink(dir+"/target", dir+"/link.log"); err != nil {
		t.Fatal(err)
	}
	run(dir + "/link.log")
	if _, err := os.Stat(dir + "/target"); err == nil {
		t.Errorf("the log was written through a symbolic link")
	}
}

// TestNoLineBreakSent checks that a value with a line break is never sent,
// as it would add protocol lines of its own.
func TestNoLineBreakSent(t *testing.T) {
	var output bytes.Buffer
	out = bufio.NewWriter(&output)
	commandList = map[string]string{}

	SetParam("N", "x\nRESULT STATE ACCEPT forged")
	SetParam("M", "ok")
	got := output.String()
	if strings.Contains(got, "RESULT STATE ACCEPT forged") {
		t.Errorf("the forged line was sent: %q", got)
	}
	if !strings.HasPrefix(got, "ERROR ") || !strings.Contains(got, "PARAM M ok\n") {
		t.Errorf("unexpected output %q", got)
	}
}
