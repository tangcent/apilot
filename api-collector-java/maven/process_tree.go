package maven

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

// taskkillTimeout is the time taskkill is given to end a process tree. Go waits
// for the end of a cancelled call only once its Cancel has returned, so a
// taskkill that never returns would hold the call for ever. A variable so that
// a test can shorten it.
var taskkillTimeout = 10 * time.Second

// taskkillCommand returns the command that ends the tree of the process pid.
// Tests replace it.
var taskkillCommand = func(ctx context.Context, pid int) *exec.Cmd {
	return exec.CommandContext(ctx, "taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
}

// endProcessTree ends a process and what it started. On Windows
// maven-indexer-cli is a .cmd file that cmd.exe runs, node runs below cmd.exe
// and a build tool below node, and ending cmd.exe alone leaves the rest
// running, so the whole tree goes. Elsewhere the CLI is run directly and only
// the process itself is ended; what it started is left to end with its output.
//
// A taskkill that fails, or does not return within taskkillTimeout and is
// ended itself, leaves the process to be ended alone, as it is elsewhere.
func endProcessTree(p *os.Process) error {
	if p == nil {
		return nil
	}
	if runtime.GOOS == "windows" {
		ctx, cancel := context.WithTimeout(context.Background(), taskkillTimeout)
		defer cancel()
		if err := taskkillCommand(ctx, p.Pid).Run(); err == nil {
			return nil
		}
	}
	return p.Kill()
}
