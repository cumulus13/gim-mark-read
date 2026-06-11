//go:build !windows

package terminal

import (
	"fmt"
	"os"
)

// Console handles terminal cursor control on Unix/macOS.
type Console struct {
	inited bool
}

// New returns a Console for stdout.
func New() *Console { return &Console{} }

// Init records the starting position. On Unix this is a no-op because
// relative cursor movement (\033[<N>A) is reliable.
func (c *Console) Init() { c.inited = true }

// ResetCursor moves the cursor up nLines using ANSI — reliable on all
// Unix/macOS terminals.
func (c *Console) ResetCursor(nLines int) {
	if c.inited && nLines > 0 {
		fmt.Fprintf(os.Stdout, "\033[%dA", nLines)
	}
}

// WriteLine writes a single line to stdout, erasing to end-of-line first
// so no stale characters remain from a longer previous frame.
func (c *Console) WriteLine(line string) {
	// \r       — go to column 0
	// \033[2K  — erase entire line
	// line     — new content (already padded to fixed width by boxRow)
	// \n       — advance to next line
	fmt.Fprintf(os.Stdout, "\r\033[2K%s\n", line)
}

// EraseLine is provided for callers that build their own output buffer.
func (c *Console) EraseLine() string { return "\033[2K" }
