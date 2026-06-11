//go:build windows

package terminal

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Console handles terminal cursor control on Windows using the Console API
// directly — no ANSI escape sequences for cursor movement or line clearing.
// Works identically on cmd.exe, PowerShell, and Windows Terminal.
type Console struct {
	stdout   windows.Handle
	startRow int16
	width    int16 // console buffer width for line clearing
	inited   bool
	isConsole bool
}

// New returns a Console bound to stdout.
func New() *Console {
	h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
	if err != nil {
		return &Console{}
	}
	var mode uint32
	isConsole := windows.GetConsoleMode(h, &mode) == nil
	return &Console{stdout: h, isConsole: isConsole}
}

// Init records the current cursor row. Call once before the first draw.
func (c *Console) Init() {
	if !c.isConsole {
		c.inited = true
		return
	}
	info, err := getCSBI(c.stdout)
	if err == nil {
		c.startRow = info.cursorPosition.y
		c.width = info.size.x
		if c.width <= 0 {
			c.width = 80
		}
	}
	c.inited = true
}

// ResetCursor moves the cursor back to the row recorded by Init using an
// absolute coordinate — immune to any interleaved stderr/stdout output.
func (c *Console) ResetCursor(_ int) {
	if !c.inited || !c.isConsole {
		return
	}
	setPos(c.stdout, 0, c.startRow)
}

// WriteLine writes a single dashboard line to stdout.
// Steps: move to col 0, get current row, write line content, fill
// remaining columns with spaces to clear any stale chars, move to next line.
// No ANSI escape sequences used — works on all Windows terminals.
func (c *Console) WriteLine(line string) {
	if !c.isConsole {
		windows.WriteFile(c.stdout, []byte(line+"\n"), nil, nil)
		return
	}

	// Move to column 0 of the current row
	windows.WriteFile(c.stdout, []byte("\r"), nil, nil)

	// Record the row we are on now
	var curRow int16
	if info, err := getCSBI(c.stdout); err == nil {
		curRow = info.cursorPosition.y
	}

	// Write the line text
	windows.WriteFile(c.stdout, []byte(line), nil, nil)

	// Erase from end of line content to right edge of console buffer.
	// visualWidth strips ANSI before counting so bold/dim codes don't skew it.
	lineW := int16(visualWidth(line))
	if spare := c.width - lineW; spare > 0 {
		fillChar(c.stdout, ' ', uint32(spare), lineW, curRow)
	}

	// Advance to next line
	windows.WriteFile(c.stdout, []byte("\n"), nil, nil)
}

// EraseLine is unused on Windows (WriteLine does its own clearing).
func (c *Console) EraseLine() string { return "" }

// ── Win32 helpers ─────────────────────────────────────────────────────────────

type wCoord struct{ x, y int16 }

type csbi struct {
	size              wCoord
	cursorPosition    wCoord
	attributes        uint16
	window            [4]int16
	maximumWindowSize wCoord
}

var (
	kernel32                    = windows.NewLazySystemDLL("kernel32.dll")
	procGetCSBI                 = kernel32.NewProc("GetConsoleScreenBufferInfo")
	procSetConsoleCursorPos     = kernel32.NewProc("SetConsoleCursorPosition")
	procFillConsoleOutputChar   = kernel32.NewProc("FillConsoleOutputCharacterW")
	procFillConsoleOutputAttrib = kernel32.NewProc("FillConsoleOutputAttribute")
)

func getCSBI(h windows.Handle) (*csbi, error) {
	var info csbi
	r, _, err := procGetCSBI.Call(uintptr(h), uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		return nil, err
	}
	return &info, nil
}

func setPos(h windows.Handle, x, y int16) {
	coord := uintptr(uint32(uint16(x)) | uint32(uint16(y))<<16)
	procSetConsoleCursorPos.Call(uintptr(h), coord)
}

func fillChar(h windows.Handle, ch rune, length uint32, x, y int16) {
	coord := uintptr(uint32(uint16(x)) | uint32(uint16(y))<<16)
	var written uint32
	procFillConsoleOutputChar.Call(
		uintptr(h),
		uintptr(ch),
		uintptr(length),
		coord,
		uintptr(unsafe.Pointer(&written)),
	)
}

// visualWidth counts terminal columns — needed for clearing calculation.
func visualWidth(s string) int {
	// Strip ANSI escapes first
	clean := stripANSI(s)
	w := 0
	for _, r := range clean {
		w += runeColWidth(r)
	}
	return w
}

func stripANSI(s string) string {
	var b strings.Builder
	inEsc := false
	for _, r := range s {
		if r == '\033' { inEsc = true; continue }
		if inEsc {
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') { inEsc = false }
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func runeColWidth(r rune) int {
	switch {
	case r == 0xFE0F:                   return 0
	case r >= 0x200B && r <= 0x200F:    return 0
	case r == 0x20E3:                   return 0
	case r >= 0x1F000 && r <= 0x1FFFF: return 2
	case r >= 0x2600 && r <= 0x27BF:   return 2
	case r >= 0x2E80 && r <= 0x9FFF:   return 2
	case r >= 0xFF01 && r <= 0xFF60:   return 2
	default:                            return 1
	}
}
