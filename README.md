# jsv

[![GoDoc](http://img.shields.io/badge/godoc-reference-blue.svg)](http://godoc.org/github.com/dgruber/jsv)
[![Go Report Card](http://goreportcard.com/badge/github.com/dgruber/jsv)](http://goreportcard.com/report/github.com/dgruber/jsv)

Grid Engine JSV (Job Submission Verifier) implementation for Go (#golang).

Check out the [Open Cluster Scheduler](https://github.com/hpc-gridware/clusterscheduler/) as
the successor of open source Grid Engine and the [Gridware Cluster Scheduler](http://www.hpc-gridware.com/)
as long term support version. Both aim to be fully compatible with Grid Engine and provide a lot
of new, modern features.

## Why Go JSV?

A JSV runs for every submitted job, so its speed limits how fast jobs can be
submitted. Measured with OCS 9.1.8, a JSV written with this library is the
fastest of the three options compared here:

| Time spent in the JSV | Go | Perl | Shell |
|---|---|---|---|
| Start of the JSV process until its first answer | 0.4 ms | 6.6 ms | 23 ms |
| One job, JSV already running | 0.009 ms | 0.059 ms | 140 ms |
| One job with 50 environment variables | 0.019 ms | 0.096 ms | 520 ms |

| Real submissions with a server JSV | Go | Perl | Shell |
|---|---|---|---|
| Time per `qsub` | 22 ms | 28 ms | 132 ms |

What this means in practice:

- **Compared to a shell JSV** the difference is large: about 110 ms per
  submitted job. The shell library starts a new process for nearly every
  helper call.
- **Compared to a Perl JSV** Go is about 6 times faster inside the JSV, but
  that is only 0.05 ms per job. In a real submission it was about 5 ms per
  job. If you have a Perl JSV that works, speed alone is a small reason to
  change.
- **A Go JSV is one static binary.** It needs no interpreter and no modules
  on the master host. In the test container the sample `jsv.pl` did not start
  until the Perl modules `Env` and `FindBin` were installed, and `jsv.sh`
  needed `bc`.
- **The compiler and tests find mistakes before a job does.** A JSV is
  ordinary Go code that can be unit tested, see `jsv_test.go` and
  `examples/jobruntime`.
- **Memory is not better.** The Go JSV process used about 8 MB, Perl 7 MB and
  the shell 3.6 MB.

Two things of the cluster scheduler itself hide a part of the difference in
9.1.8:

- With a server JSV qmaster waits in steps of 10 ms for the answers, about
  20 ms per job. The 22 ms of the Go JSV are nearly all this waiting (CS-3370,
  fixed after 9.1.8).
- With a client JSV (`qsub -jsv`) every submission took about one second
  longer, whatever the JSV is written in: 1.04 s with Go, 1.05 s with Perl,
  1.16 s with the shell. `qsub` loses that second when it stops the JSV
  (CS-3417).

### How it was measured

- The sample JSVs `jsv.sh` and `jsv.pl` that come with the cluster scheduler
  in `$SGE_ROOT/util/resources/jsv`, against a Go program with the same rules
  (`examples/sample`). All three gave the same answer for the test job. One
  rule that only `jsv.pl` has was removed from it, and the request for the
  job environment was added or removed so that all three do the same.
- Time spent in the JSV: `test/cmd/jsvbench` starts the JSV and talks the JSV
  protocol to it like qmaster does, with a job of 24 parameters. Median of
  three runs with 3000 jobs each (shell: 200 jobs, 60 with environment) and
  30 process starts each.
- Real submissions: 200 `qsub` calls per batch with the JSV set as `jsv_url`,
  median of five batches. A `qsub` without any JSV took between 5 and 26 ms
  in these batches, so the numbers do not show the cost of the JSV alone.
- Environment: single-node OCS 9.1.8 in a Rocky Linux 9 container on Docker
  (Apple M4 Pro, linux/arm64), bash 5.1.8, Perl 5.32.1, Go 1.27.4, library
  version 1.0.0, December 2026.
- Starting processes is slower in a container on macOS than on Linux
  hardware. That hurts the shell JSV most. Expect smaller differences to the
  shell JSV on a real cluster; measure there before you rely on the numbers.

To repeat the measurement on a submit host:

    go build -o sample ./examples/sample
    go build -o jsvbench ./test/cmd/jsvbench
    ./jsvbench ./sample
    ./jsvbench -jobs 200 $SGE_ROOT/util/resources/jsv/jsv.sh
    ./jsvbench $SGE_ROOT/util/resources/jsv/jsv.pl

## What is it?

JSV or Job Submission Verifiers are a part of the Grid Engine cluster scheduler eco system.
JSV scripts or binaries are executed after a job was submitted and before the job is
accepted by the cluster scheduler / manager (the Grid Engine master process).
They are a powerful tool for an administrator to inspect, correct, and set job
submission parameters for jobs based on his own logic.

An example would be only allowing jobs with a certain sizes (number of cores/
slots requested) at a certain time. Another one would be adding a predefined
dynamically created accounting string for each job. JSV scripts can also be used
for gathering job submission statistics or draining the cluster by rejecting all
jobs before a cluster upgrade happens.

For more information please consult your Univa Grid Engine documentation
and the man pages ([JSV man page](http://gridengine.eu/mangridengine/htmlman1/jsv.html)
and [qsub man page](http://gridengine.eu/mangridengine/htmlman1/qsub.html)).

## How to use it?

    go get github.com/dgruber/jsv@v1.0.0

The library needs Go 1.25 or newer. Once you have it, please consult the
examples in the examples directory: `simple` sets a parameter for every job,
`jobruntime` checks and corrects a resource request and comes with tests,
`sample` is the Go version of the sample scripts `jsv.sh` and `jsv.pl` of the
cluster scheduler. Please consult the JSV documentation of Grid Engine for a
more detailed description.

## Example

Go to examples directory. Compile the example:

    git clone https://github.com/dgruber/jsv.git
    cd jsv/examples/simple

    go build example.go

The example adds the *-binding linear:1* core binding request to the *qsub* job submission.

In order to use it as client side JSV add the binary on *qsub* command line.

    qsub -jsv ./example -b y /bin/sleep 123

Check the *qsub* parameters in *qstat*. It added the new parameter.

An administrator certainly wants to enforce rules encoded in the JSV application for
*each* job, even when it not requests the *-jsv* parameter. Grid Engine /
**Gridware Cluster Scheduler** allows to configure the location of a global JSV
script executed for all jobs by the master process.

This is called *server sided JSV*.

In order to use your application as server side JSV you need to be Grid Engine
admin user. Set the path to the binary in *jsv_url* in the global configuration
*qconf -mconf global*. Then it is executed for each submitted job automatically.

    qsub -b y /bin/sleep 123


## Logging

For debugging, the library can write every line it sends to a log file. It is
off by default:

    jsv.LoggingEnabled = true
    jsv.Run(true, verify, nil)

- The default log file is `/tmp/jsv_<pid>.log`, one file per JSV process.
  Before version 1.0.0 it was the single file `/tmp/jsv_logfile.log`. Qmaster
  runs several server JSV processes, one per worker thread, so a server JSV
  writes several files. A client JSV with logging turned on leaves one file
  per `qsub`.
- For another place set `jsv.Logfile` before `jsv.Run()`, for example to a
  directory that only the user of the JSV can write. Keep the process id in
  the name for a server JSV, otherwise the lines of several processes mix.
- The file is created with mode 0600 and the log is appended. If a process
  id is used again, the new process appends to the old file of the same user.
- The file is not used if it is a symbolic link, belongs to another user or
  has a second hard link. Logging is then turned off and `jsv.LoggingEnabled`
  is set to false.
  On Windows these checks are not available.
