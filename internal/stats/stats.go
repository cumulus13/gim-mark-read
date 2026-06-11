package stats

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cumulus13/gmail-mark-read/internal/terminal"
)

// Status represents the processing state of an account.
type Status string

const (
	StatusQueued      Status = "queued"
	StatusConnecting  Status = "connecting"
	StatusLoggingIn   Status = "logging in"
	StatusSearching   Status = "searching"
	StatusMarking     Status = "marking"
	StatusCompleted   Status = "completed"
	StatusFailed      Status = "failed"
	StatusSkipped     Status = "skipped (no unread)"
	StatusCancelled   Status = "cancelled"
)

// ─── Account ──────────────────────────────────────────────────────────────────

type Account struct {
	Name      string
	Email     string
	total     atomic.Int64
	processed atomic.Int64
	errors    atomic.Int64
	startTime time.Time
	mu        sync.Mutex
	status    Status
	folder    string
}

func newAccount(name, email string) *Account {
	return &Account{
		Name:      name,
		Email:     email,
		startTime: time.Now(),
		status:    StatusQueued,
	}
}

func (a *Account) SetStatus(s Status)     { a.mu.Lock(); a.status = s; a.mu.Unlock() }
func (a *Account) SetFolder(f string)     { a.mu.Lock(); a.folder = f; a.mu.Unlock() }
func (a *Account) SetTotal(n int64)       { a.total.Store(n) }
func (a *Account) AddTotal(n int64)       { a.total.Add(n) }
func (a *Account) AddProcessed(n int64)   { a.processed.Add(n) }
func (a *Account) AddErrors(n int64)      { a.errors.Add(n) }
func (a *Account) Status() Status         { a.mu.Lock(); defer a.mu.Unlock(); return a.status }
func (a *Account) Folder() string         { a.mu.Lock(); defer a.mu.Unlock(); return a.folder }
func (a *Account) Total() int64           { return a.total.Load() }
func (a *Account) Processed() int64       { return a.processed.Load() }
func (a *Account) Errors() int64          { return a.errors.Load() }
func (a *Account) Elapsed() time.Duration { return time.Since(a.startTime) }

// ─── Global ───────────────────────────────────────────────────────────────────

type Global struct {
	mu        sync.RWMutex
	byName    map[string]*Account
	ordered   []*Account // insertion-order, stable after all Registers
	total     int
	completed atomic.Int32
	failed    atomic.Int32

	dashMu    sync.Mutex
	console   *terminal.Console
	firstDraw bool
	fixedRows int
}

func NewGlobal(total int) *Global {
	return &Global{
		byName:    make(map[string]*Account, total),
		ordered:   make([]*Account, 0, total),
		total:     total,
		firstDraw: true,
		console:   terminal.New(),
	}
}

// Register adds an account. Call for ALL accounts before StartDashboard.
func (g *Global) Register(name, email string) *Account {
	a := newAccount(name, email)
	g.mu.Lock()
	g.byName[name] = a
	g.ordered = append(g.ordered, a)
	g.mu.Unlock()
	return a
}

func (g *Global) Get(name string) *Account {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.byName[name]
}

func (g *Global) MarkCompleted() { g.completed.Add(1) }
func (g *Global) MarkFailed()    { g.failed.Add(1) }

// StartDashboard starts the live-refresh goroutine.
// All accounts MUST be registered before calling this.
func (g *Global) StartDashboard(ctx context.Context) chan struct{} {
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				g.render()
			case <-stop:
				return
			case <-ctx.Done():
				return
			}
		}
	}()
	return stop
}

// PrintFinal renders one last time then adds a blank separator line.
func (g *Global) PrintFinal() {
	g.render()
	fmt.Fprintln(os.Stdout)
}

// ─── Render ───────────────────────────────────────────────────────────────────

const (
	innerW   = 68
	barWidth = 22
)

func (g *Global) render() {
	// Snapshot state under read lock so we don't hold it during I/O
	g.mu.RLock()
	accounts := make([]*Account, len(g.ordered))
	copy(accounts, g.ordered)
	g.mu.RUnlock()

	completed := int(g.completed.Load())
	failed    := int(g.failed.Load())
	active    := g.total - completed - failed
	if active < 0 {
		active = 0
	}

	lines := buildLines(accounts, g.total, completed, failed, active)

	// Single writer to stdout
	g.dashMu.Lock()
	defer g.dashMu.Unlock()

	if g.firstDraw {
		// Snapshot cursor position BEFORE writing anything.
		// fixedRows is set here and never changes — account list is frozen.
		g.console.Init()
		g.fixedRows = len(lines)
		g.firstDraw = false
	} else {
		// Jump back to the exact row the dashboard started on.
		// On Windows: absolute SetConsoleCursorPosition.
		// On Unix:    relative \033[<N>A.
		g.console.ResetCursor(g.fixedRows)
	}

	// Write each line using the platform's native clear+write.
	// console.WriteLine handles \r, line clearing, and \n internally.
	for _, line := range lines {
		g.console.WriteLine(line)
	}
}

// ─── Line builder ─────────────────────────────────────────────────────────────

func buildLines(accounts []*Account, total, completed, failed, active int) []string {
	var lines []string
	add := func(s string) { lines = append(lines, s) }

	add(boxTop())
	add(boxRow("  \033[1mGMAIL MARK-ALL-AS-READ\033[0m  v2.0"))
	add(boxMid())

	for _, a := range accounts {
		status  := a.Status()
		folder  := a.Folder()
		elapsed := a.Elapsed().Round(time.Second)
		proc    := a.Processed()
		tot     := a.Total()
		errs    := a.Errors()

		// Row 1 layout (all visual widths, inside innerW=68):
		//   "  " (2) + icon (2) + "  " (2) + name (20) + "  " (2) + detail (28) + "  " (2) + elapsed (8) = 68 ✓
		row1 := fmt.Sprintf("  %s  %s  %s  %s",
			iconFor(status),
			padRight(a.Name, 20),
			padRight(statusDetail(status, folder), 28),
			padLeft(fmtElapsed(elapsed), 8),
		)
		add(boxRow(row1))

		// Row 2: progress bar or idle hint
		var row2 string
		if tot > 0 {
			pct := float64(proc) / float64(tot) * 100
			// "  " (2) + bar (24) + "  " (2) + pct (6) + "  " (2) + "NNNNNN/NNNNNN" (13) + "  errs:NNN" (10) = 59, padded by boxRow
			row2 = fmt.Sprintf("  %s  %5.1f%%  %6d/%-6d  errs:%-3d",
				progressBar(proc, tot, barWidth), pct, proc, tot, errs)
		} else {
			row2 = fmt.Sprintf("  \033[2m%s...\033[0m", string(status))
		}
		add(boxRow(row2))

		add(boxSep())
	}

	add(boxRow(fmt.Sprintf("  total:%-3d  active:%-3d  done:%-3d  failed:%-3d",
		total, active, completed, failed)))
	add(boxBot())

	return lines
}

// ─── Box drawing ──────────────────────────────────────────────────────────────

func boxTop() string { return "╔" + strings.Repeat("═", innerW) + "╗" }
func boxBot() string { return "╚" + strings.Repeat("═", innerW) + "╝" }
func boxMid() string { return "╠" + strings.Repeat("═", innerW) + "╣" }
func boxSep() string { return "╟" + strings.Repeat("─", innerW) + "╢" }

// boxRow pads/truncates s to exactly innerW visual columns, then wraps in ║…║.
// ANSI escapes are stripped before width measurement.
func boxRow(s string) string {
	w := visualWidth(stripANSI(s))
	switch {
	case w < innerW:
		s += strings.Repeat(" ", innerW-w)
	case w > innerW:
		s = visualTruncate(s, innerW)
	}
	return "║" + s + "║"
}

// ─── Unicode visual width (no external deps) ─────────────────────────────────

func visualWidth(s string) int {
	n := 0
	for _, r := range s {
		n += runeWidth(r)
	}
	return n
}

func runeWidth(r rune) int {
	switch {
	case r == 0xFE0F:                   return 0 // variation selector-16
	case r >= 0x200B && r <= 0x200F:    return 0 // zero-width
	case r == 0x20E3:                   return 0 // combining enclosing keycap
	case r >= 0x1F000 && r <= 0x1FFFF: return 2 // emoji block
	case r >= 0x2600 && r <= 0x27BF:   return 2 // misc symbols + dingbats (✅❌⛔💤🔗🔍)
	case r >= 0x2E80 && r <= 0x9FFF:   return 2 // CJK unified
	case r >= 0xF900 && r <= 0xFAFF:   return 2 // CJK compat
	case r >= 0xFF01 && r <= 0xFF60:   return 2 // fullwidth forms
	default:                            return 1
	}
}

// visualTruncate cuts s to at most maxCols terminal columns, preserving ANSI escapes.
func visualTruncate(s string, maxCols int) string {
	cols, inEsc := 0, false
	var out strings.Builder
	for _, r := range s {
		if r == '\033' {
			inEsc = true
		}
		if inEsc {
			out.WriteRune(r)
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
				inEsc = false
			}
			continue
		}
		rw := runeWidth(r)
		if cols+rw > maxCols {
			break
		}
		out.WriteRune(r)
		cols += rw
	}
	return out.String()
}

func stripANSI(s string) string {
	inEsc := false
	var out strings.Builder
	for _, r := range s {
		if r == '\033' {
			inEsc = true
			continue
		}
		if inEsc {
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
				inEsc = false
			}
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

func padRight(s string, n int) string {
	w := visualWidth(s)
	if w >= n {
		return visualTruncate(s, n)
	}
	return s + strings.Repeat(" ", n-w)
}

func padLeft(s string, n int) string {
	w := visualWidth(s)
	if w >= n {
		return s
	}
	return strings.Repeat(" ", n-w) + s
}

// ─── Display helpers ──────────────────────────────────────────────────────────

func statusDetail(s Status, folder string) string {
	if folder != "" && s == StatusMarking {
		return "marking · " + folder
	}
	return string(s)
}

func iconFor(s Status) string {
	switch s {
	case StatusCompleted:                   return "✅"
	case StatusFailed:                      return "❌"
	case StatusCancelled:                   return "⛔"
	case StatusSkipped:                     return "💤"
	case StatusConnecting, StatusLoggingIn: return "🔗"
	case StatusSearching:                   return "🔍"
	case StatusMarking:                     return "✏️"
	default:                                return "🕐"
	}
}

func progressBar(done, total int64, width int) string {
	if total == 0 {
		return "[" + strings.Repeat("░", width) + "]"
	}
	filled := int(float64(done) / float64(total) * float64(width))
	if filled > width {
		filled = width
	}
	return "[" + strings.Repeat("█", filled) + strings.Repeat("░", width-filled) + "]"
}

func fmtElapsed(d time.Duration) string {
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60
	if h > 0 {
		return fmt.Sprintf("%dh%02dm%02ds", h, m, s)
	}
	if m > 0 {
		return fmt.Sprintf("%dm%02ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}
