// Command sample is the Go version of the sample JSV scripts jsv.sh and
// jsv.pl, which come with the cluster scheduler in
// $SGE_ROOT/util/resources/jsv. It applies the same rules:
//
//   - binary jobs are rejected
//   - parallel jobs must request a multiple of 16 slots
//   - h_vmem is removed from the hard resource requests and the job is
//     rejected for now (reject wait)
//   - h_data is removed from the hard resource requests and the job is
//     accepted with that correction
//   - the job context gets a=1 (or a is increased by one), b is removed
//     and c is added
//
// With the argument -env it also asks for the environment of the job, like
// jsv.pl does.
package main

import (
	"os"
	"strconv"

	"github.com/dgruber/jsv"
)

func onStart() {
	if len(os.Args) > 1 && os.Args[1] == "-env" {
		jsv.SendEnv()
	}
}

func verify() {
	if binary, _ := jsv.GetParam("b"); binary == "y" {
		jsv.Reject("Binary job is rejected.")
		return
	}

	if pe, _ := jsv.GetParam("pe_name"); pe != "" {
		peMin, _ := jsv.GetParam("pe_min")
		slots, err := strconv.Atoi(peMin)
		if err != nil {
			jsv.Reject("Parallel job has no numeric slot request")
			return
		}
		if slots%16 != 0 {
			jsv.Reject("Parallel job does not request a multiple of 16 slots")
			return
		}
	}

	context, _ := jsv.GetParam("CONTEXT")
	rejectForNow := false
	corrected := false

	if jsv.SubIsParam("l_hard", "h_vmem") {
		jsv.SubDelParam("l_hard", "h_vmem")
		rejectForNow = true
		if context == "client" {
			jsv.LogInfo("h_vmem as hard resource requirement has been deleted")
		}
	}
	if jsv.SubIsParam("l_hard", "h_data") {
		jsv.SubDelParam("l_hard", "h_data")
		corrected = true
		if context == "client" {
			jsv.LogInfo("h_data as hard resource requirement has been deleted")
		}
	}

	if jsv.IsParam("ac") {
		next := 1
		if value, exists := jsv.SubGetParam("ac", "a"); exists {
			if number, err := strconv.Atoi(value); err == nil {
				next = number + 1
			}
		}
		jsv.SubAddParam("ac", "a", strconv.Itoa(next))
		jsv.SubDelParam("ac", "b")
		jsv.SubAddParam("ac", "c", "")
	}

	switch {
	case rejectForNow:
		jsv.RejectWait("Job is rejected. It might be submitted later.")
	case corrected:
		jsv.Correct("Job was modified before it was accepted")
	default:
		jsv.Accept("Job is accepted")
	}
}

func main() {
	jsv.Run(true, verify, onStart)
}
