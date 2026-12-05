// Package monitor supports commands that td monitor runs as hooks.
package monitor

import (
	"bufio"
	"fmt"
	"os"
)

// Hold waits for Enter when td monitor handed over its terminal, which it
// redraws the moment the hook exits, taking any message with it.
func Hold(prog string) {
	if os.Getenv("TD_MONITOR") != "" {
		fmt.Fprintf(os.Stderr, "%s: press enter to return to td monitor ", prog)
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
}
