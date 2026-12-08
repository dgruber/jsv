// Command jsvbench measures a JSV script or binary the way qmaster talks to
// it: it starts the JSV, sends jobs over the JSV protocol and waits for the
// result of each one.
//
// It reports two things:
//
//   - start: the time from starting the process until it answers the first
//     START command. A client JSV pays this for every qsub.
//   - job: the time one job takes in a JSV process that is already running.
//     A server JSV pays this for every job.
//
// Usage: jsvbench [-jobs N] [-starts N] [-envs N] <jsv> [arguments]
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// jobParams is what a qsub of a script with some common options looks like.
var jobParams = []string{
	"PARAM VERSION 1.0",
	"PARAM CONTEXT server",
	"PARAM CLIENT qsub",
	"PARAM USER testuser",
	"PARAM GROUP testgroup",
	"PARAM CMDNAME /home/testuser/job.sh",
	"PARAM CMDARGS 2",
	"PARAM CMDARG0 input.dat",
	"PARAM CMDARG1 output.dat",
	"PARAM N benchjob",
	"PARAM A project42",
	"PARAM b n",
	"PARAM cwd /home/testuser/work",
	"PARAM e /home/testuser/work/err",
	"PARAM o /home/testuser/work/out",
	"PARAM j n",
	"PARAM m n",
	"PARAM M testuser@example.com",
	"PARAM p 0",
	"PARAM r n",
	"PARAM S /bin/sh",
	"PARAM q_hard all.q",
	"PARAM l_hard h_rt=3600,mem_free=2G,h_data=4G",
	"PARAM ac a=1,b=2",
}

// jsvProcess is a running JSV with its protocol streams.
type jsvProcess struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  *bufio.Reader
	sendEnv bool
}

func startJSV(command []string) (*jsvProcess, error) {
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &jsvProcess{cmd: cmd, stdin: stdin, stdout: bufio.NewReader(stdout)}, nil
}

func (p *jsvProcess) send(line string) error {
	_, err := io.WriteString(p.stdin, line+"\n")
	return err
}

// start sends START and reads until the JSV answers STARTED.
func (p *jsvProcess) start() error {
	if err := p.send("START"); err != nil {
		return err
	}
	for {
		line, err := p.stdout.ReadString('\n')
		if err != nil {
			return fmt.Errorf("no STARTED from the JSV: %w", err)
		}
		line = strings.TrimSpace(line)
		switch {
		case line == "STARTED":
			return nil
		case line == "SEND ENV":
			p.sendEnv = true
		case strings.HasPrefix(line, "ERROR"):
			return fmt.Errorf("JSV answered %q", line)
		}
	}
}

// verify sends one job and returns the state of the RESULT line.
func (p *jsvProcess) verify(envs []string) (string, error) {
	if err := p.start(); err != nil {
		return "", err
	}
	var job strings.Builder
	for _, line := range jobParams {
		job.WriteString(line + "\n")
	}
	if p.sendEnv {
		for _, line := range envs {
			job.WriteString(line + "\n")
		}
	}
	job.WriteString("BEGIN\n")
	if _, err := io.WriteString(p.stdin, job.String()); err != nil {
		return "", err
	}
	for {
		line, err := p.stdout.ReadString('\n')
		if err != nil {
			return "", fmt.Errorf("no RESULT from the JSV: %w", err)
		}
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "RESULT" {
			return fields[2], nil
		}
		if len(fields) >= 1 && fields[0] == "ERROR" {
			return "", fmt.Errorf("JSV answered %q", strings.TrimSpace(line))
		}
	}
}

func (p *jsvProcess) stop() {
	p.send("QUIT")
	p.stdin.Close()
	p.cmd.Wait()
}

// residentKB returns the resident memory of the process in kB on Linux and 0
// where /proc is not available.
func (p *jsvProcess) residentKB() int {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", p.cmd.Process.Pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		var kb int
		if n, _ := fmt.Sscanf(line, "VmRSS: %d kB", &kb); n == 1 {
			return kb
		}
	}
	return 0
}

func makeEnvs(count int) []string {
	envs := make([]string, 0, count)
	for i := 0; i < count; i++ {
		envs = append(envs, fmt.Sprintf("ENV ADD BENCH_VAR_%d /opt/software/package%d/bin:/usr/local/bin:/usr/bin:/bin", i, i))
	}
	return envs
}

func percentile(sorted []time.Duration, p float64) time.Duration {
	return sorted[int(float64(len(sorted)-1)*p)]
}

func report(name string, durations []time.Duration) {
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	var total time.Duration
	for _, d := range durations {
		total += d
	}
	mean := total / time.Duration(len(durations))
	fmt.Printf("%s n=%d median_us=%d p95_us=%d mean_us=%d per_second=%.0f\n", name, len(durations),
		percentile(durations, 0.5).Microseconds(), percentile(durations, 0.95).Microseconds(),
		mean.Microseconds(), float64(time.Second)/float64(mean))
}

func main() {
	jobs := flag.Int("jobs", 1000, "jobs sent to one running JSV process")
	starts := flag.Int("starts", 50, "process starts measured")
	envCount := flag.Int("envs", 50, "environment variables sent per job if the JSV asks for them")
	flag.Parse()
	command := flag.Args()
	if len(command) == 0 {
		log.Fatal("usage: jsvbench [-jobs N] [-starts N] [-envs N] <jsv> [arguments]")
	}
	envs := makeEnvs(*envCount)

	startTimes := make([]time.Duration, 0, *starts)
	for i := 0; i < *starts; i++ {
		begin := time.Now()
		p, err := startJSV(command)
		if err != nil {
			log.Fatal(err)
		}
		if err := p.start(); err != nil {
			log.Fatal(err)
		}
		startTimes = append(startTimes, time.Since(begin))
		p.stop()
	}
	report("start", startTimes)

	p, err := startJSV(command)
	if err != nil {
		log.Fatal(err)
	}
	results := map[string]int{}
	jobTimes := make([]time.Duration, 0, *jobs)
	for i := 0; i < *jobs; i++ {
		begin := time.Now()
		state, err := p.verify(envs)
		if err != nil {
			log.Fatalf("job %d: %v", i+1, err)
		}
		jobTimes = append(jobTimes, time.Since(begin))
		results[state]++
	}
	report("job", jobTimes)
	fmt.Printf("results=%v env_sent=%v resident_kb=%d\n", results, p.sendEnv, p.residentKB())
	p.stop()
}
