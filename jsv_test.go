package jsv

import (
	"bufio"
	"bytes"
	"io"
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
