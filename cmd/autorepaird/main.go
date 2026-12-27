// Command autorepaird is the self-repair daemon. It owns the schedule and drives
// an adapter through the phase 0-4 machine.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/RustyRaptor/autorepair-agent/internal/core"
)

func main() { Run(os.Args[1:], os.Stdout) }

// Run is the process entry. A non-zero exit happens only on a fatal startup
// error, which the daemon loop reports itself once it exists.
func Run(args []string, out io.Writer) {
	budgets := core.DefaultBudgets()
	if len(args) > 0 && args[0] == "status" {
		_, _ = fmt.Fprintf(out, "detect every %s | recover %d x %s | search %d x %s | llm-search %d x %s | patch %d\n",
			budgets.DetectEvery, budgets.RecoverAttempts, budgets.RecoverEvery,
			budgets.SearchAttempts, budgets.SearchEvery,
			budgets.LLMSearchAttempts, budgets.LLMSearchEvery, budgets.PatchAttempts)
		return
	}
	_, _ = fmt.Fprintln(out, "autorepaird: no adapter registered yet")
}
