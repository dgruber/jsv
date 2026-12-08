package jsv

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"runtime"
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
// parts of a log line and never writes through a symbolic or hard link.
func TestLogfileSafe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes, owners and O_NOFOLLOW are not available on Windows")
	}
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

	// a hard link to another file of the same user (issue #7)
	if err := os.WriteFile(dir+"/other", []byte("mine\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(dir+"/other", dir+"/hardlink.log"); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	LoggingEnabled = true
	run(dir + "/hardlink.log")
	if content, _ := os.ReadFile(dir + "/other"); string(content) != "mine\n" {
		t.Errorf("the log was written through a hard link: %q", content)
	}
}

// TestLogLineBreaks checks that a line break in a log message does not cost
// the job: it is cut at the end and becomes a blank inside (issue #4).
func TestLogLineBreaks(t *testing.T) {
	var output bytes.Buffer
	out = bufio.NewWriter(&output)
	commandList = map[string]string{}
	environmentList = map[string]string{"V": "a\nb"}

	LogInfo("checked job\n")
	LogWarning("two\nlines\r\n")
	LogError("a\r\nb\rc\n\n")
	ShowEnvs()

	want := "LOG INFO checked job\n" +
		"LOG WARNING two lines\n" +
		"LOG ERROR a b c\n" +
		"LOG INFO got env jsv_env_V=a b\n"
	if output.String() != want {
		t.Errorf("got %q, expected %q", output.String(), want)
	}
}

// TestSubParamsWithoutValue checks lists like q_hard, whose entries have no
// value: an empty value never writes "name=" (issue #5).
func TestSubParamsWithoutValue(t *testing.T) {
	var output bytes.Buffer
	out = bufio.NewWriter(&output)
	commandList = map[string]string{"q_hard": "long.q,short.q", "l_hard": "h_rt=10"}

	SubAddParam("q_hard", "long.q", "")
	if output.Len() != 0 {
		t.Errorf("adding an existing queue sent %q", output.String())
	}
	SubAddParam("q_hard", "all.q", "")
	if got, _ := GetParam("q_hard"); got != "long.q,short.q,all.q" {
		t.Errorf("adding all.q gave %q", got)
	}
	SubAddParam("l_hard", "h_rt", "")
	if got, _ := GetParam("l_hard"); got != "h_rt" {
		t.Errorf("an empty value for h_rt gave %q", got)
	}
	SubAddParam("l_hard", "h_rt", "20")
	if got, _ := GetParam("l_hard"); got != "h_rt=20" {
		t.Errorf("a value for h_rt gave %q", got)
	}
	SubAddParam("pe_name", "mpi", "")
	if got, _ := GetParam("pe_name"); got != "mpi" {
		t.Errorf("the first entry of a new list gave %q", got)
	}
	if strings.Contains(output.String(), "=\n") || strings.Contains(output.String(), "=,") {
		t.Errorf("an entry with \"=\" and no value was sent: %q", output.String())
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

// TestEnvEscaping checks that environment values are decoded when received
// and encoded when sent from protocol version 1.1 on, and passed on as they
// are with an older, missing or invalid version.
func TestEnvEscaping(t *testing.T) {
	const sent = `C:\dir a\tb\\nc`
	const decoded = "C:\\dir a\tb\\nc"

	tests := []struct {
		name    string
		version string // the PARAM line, empty for none
		want    string // the value the JSV sees
		answer  string // the ENV MOD line for that value with `\x` appended
	}{
		{"1.1", "PARAM VERSION 1.1\n", decoded, `ENV MOD V C:\\dir a\tb\\nc\\x`},
		{"1.10", "PARAM VERSION 1.10\n", decoded, `ENV MOD V C:\\dir a\tb\\nc\\x`},
		{"2.0", "PARAM VERSION 2.0\n", decoded, `ENV MOD V C:\\dir a\tb\\nc\\x`},
		{"1.0", "PARAM VERSION 1.0\n", sent, `ENV MOD V ` + sent + `\x`},
		{"missing", "", sent, `ENV MOD V ` + sent + `\x`},
		{"invalid", "PARAM VERSION x.y\n", sent, `ENV MOD V ` + sent + `\x`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			input := "START\n" + tc.version + "ENV ADD V " + sent + "\nBEGIN\nQUIT\n"
			in = bufio.NewReader(strings.NewReader(input))
			out = bufio.NewWriter(&output)
			state = initialized

			var got string
			Run(true, func() {
				got, _ = GetEnv("V")
				ModEnv("V", got+`\x`)
				Accept("")
			}, nil)

			if got != tc.want {
				t.Errorf("the value is %q, expected %q", got, tc.want)
			}
			if !strings.Contains(output.String(), tc.answer+"\n") {
				t.Errorf("expected the line %q in %q", tc.answer, output.String())
			}
		})
	}
}

// TestEnvEscapingPerJob checks that the protocol version of one job is not
// used for the next one of the same JSV process.
func TestEnvEscapingPerJob(t *testing.T) {
	var output bytes.Buffer
	input := "START\nPARAM VERSION 1.1\nENV ADD V a\\tb\nBEGIN\n" +
		"START\nENV ADD V a\\tb\nBEGIN\nQUIT\n"
	in = bufio.NewReader(strings.NewReader(input))
	out = bufio.NewWriter(&output)
	state = initialized

	var got []string
	Run(true, func() {
		value, _ := GetEnv("V")
		got = append(got, value)
		Accept("")
	}, nil)

	if len(got) != 2 || got[0] != "a\tb" || got[1] != `a\tb` {
		t.Errorf("the values are %q, expected the first decoded and the second as sent", got)
	}
}

// TestShowEnvs checks that a value with a line break is shown escaped in one
// line and neither adds a protocol line nor ends in an error.
func TestShowEnvs(t *testing.T) {
	var output bytes.Buffer
	input := "START\nPARAM VERSION 1.1\n" +
		`ENV ADD V a\nRESULT STATE ACCEPT` + "\nSHOW\nQUIT\n"
	in = bufio.NewReader(strings.NewReader(input))
	out = bufio.NewWriter(&output)
	state = initialized

	Run(true, func() {}, nil)
	commandList = make(map[string]string)
	environmentList = make(map[string]string)

	if !strings.Contains(output.String(), `LOG INFO got env jsv_env_V=a\nRESULT STATE ACCEPT`+"\n") {
		t.Errorf("the value was not shown escaped: %q", output.String())
	}
	if strings.Contains(output.String(), "ERROR") {
		t.Errorf("unexpected error: %q", output.String())
	}
}

// TestEnvWithoutValue checks that an ENV line without a value or with an
// unusable name is never sent, as qmaster would leave the rest of the answer
// for the next job (CS-3415). The JSV reports an error instead.
func TestEnvWithoutValue(t *testing.T) {
	tests := []struct {
		name string
		set  func()
	}{
		{"AddEnv without value", func() { AddEnv("V", "") }},
		{"ModEnv without value", func() { ModEnv("V", "") }},
		{"AddEnv without name", func() { AddEnv("", "x") }},
		{"ModEnv with a blank in the name", func() { ModEnv("A B", "x") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			out = bufio.NewWriter(&output)
			commandList = map[string]string{}
			environmentList = map[string]string{"V": "old"}

			tc.set()

			got := output.String()
			if !strings.HasPrefix(got, "ERROR ") || strings.Count(got, "\n") != 1 {
				t.Errorf("expected one ERROR line, got %q", got)
			}
			if strings.Contains(got, "ENV ") {
				t.Errorf("an ENV line was sent: %q", got)
			}
			if value, _ := GetEnv("V"); value != "old" || len(environmentList) != 1 {
				t.Errorf("the environment was changed: %q", environmentList)
			}
		})
	}

	var output bytes.Buffer
	out = bufio.NewWriter(&output)
	environmentList = map[string]string{}
	AddEnv("A", "x")
	ModEnv("A", "y z")
	if output.String() != "ENV ADD A x\nENV MOD A y z\n" {
		t.Errorf("valid values gave %q", output.String())
	}
}
