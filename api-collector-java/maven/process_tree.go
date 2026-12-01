package maven

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
)

// endProcessTree ends a process and what it started. On Windows
// maven-indexer-cli is a .cmd file that cmd.exe runs, node runs below cmd.exe
// and a build tool below node, and ending cmd.exe alone leaves the rest
// running, so the whole tree goes. Elsewhere the CLI is run directly and only
// the process itself is ended; what it started is left to end with its output.
func endProcessTree(p *os.Process) error {
	if p == nil {
		return nil
	}
	if runtime.GOOS == "windows" {
		if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p.Pid)).Run(); err == nil {
			return nil
		}
	}
	return p.Kill()
}
