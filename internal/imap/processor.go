package imap

import (
	"context"
	"crypto/tls"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	goimap "github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"

	"github.com/cumulus13/gmail-mark-read/internal/config"
	"github.com/cumulus13/gmail-mark-read/internal/logger"
	"github.com/cumulus13/gmail-mark-read/internal/stats"
)

// Result is the outcome for a single account.
type Result struct {
	Name string
	Err  error
}

// Processor orchestrates concurrent account processing.
type Processor struct {
	cfg        *config.Global
	log        *logger.Logger
	dryRun     bool
	allFolders bool
}

func NewProcessor(cfg *config.Global, log *logger.Logger, dryRun, allFolders bool) *Processor {
	return &Processor{cfg: cfg, log: log, dryRun: dryRun, allFolders: allFolders}
}

// Run processes all enabled accounts concurrently, bounded by MaxConnections.
// It blocks until all accounts finish or ctx is cancelled.
func (p *Processor) Run(ctx context.Context, accounts []config.Account, gs *stats.Global) []Result {
	sem := make(chan struct{}, p.cfg.MaxConnections)
	results := make([]Result, len(accounts))
	var wg sync.WaitGroup

	for i, acc := range accounts {
		// Accounts are pre-registered in main before StartDashboard; just look up.
		as := gs.Get(acc.Name)
		if as == nil {
			// Fallback: register if somehow missing
			as = gs.Register(acc.Name, acc.Email)
		}

		wg.Add(1)
		go func(idx int, a config.Account, as *stats.Account) {
			defer wg.Done()

			// Acquire semaphore slot
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				as.SetStatus(stats.StatusCancelled)
				gs.MarkFailed()
				results[idx] = Result{Name: a.Name, Err: ctx.Err()}
				return
			}

			al := p.log.For(a.Name)
			err := p.processWithRetry(ctx, a, as, al)
			results[idx] = Result{Name: a.Name, Err: err}

			if err != nil {
				gs.MarkFailed()
			} else {
				gs.MarkCompleted()
			}
		}(i, acc, as)

		// Stagger connection starts to avoid simultaneous auth bursts
		time.Sleep(300 * time.Millisecond)
	}

	wg.Wait()
	return results
}

// processWithRetry wraps processAccount with exponential backoff.
func (p *Processor) processWithRetry(ctx context.Context, acc config.Account, as *stats.Account, al *logger.AccountLogger) error {
	maxAttempts := p.cfg.MaxRetries + 1
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if ctx.Err() != nil {
			as.SetStatus(stats.StatusCancelled)
			return ctx.Err()
		}

		err := p.processAccount(ctx, acc, as, al)
		if err == nil {
			return nil
		}

		lastErr = err

		// Don't retry auth failures
		if isAuthError(err) {
			al.Error("Authentication failed — not retrying", "error", err)
			as.SetStatus(stats.StatusFailed)
			return err
		}

		if attempt < maxAttempts {
			delay := backoff(attempt)
			al.Warn(fmt.Sprintf("Attempt %d/%d failed, retrying in %s", attempt, maxAttempts, delay),
				"error", err)
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				as.SetStatus(stats.StatusCancelled)
				return ctx.Err()
			}
		}
	}

	as.SetStatus(stats.StatusFailed)
	return fmt.Errorf("failed after %d attempt(s): %w", maxAttempts, lastErr)
}

// processAccount performs the actual IMAP work for one account.
func (p *Processor) processAccount(ctx context.Context, acc config.Account, as *stats.Account, al *logger.AccountLogger) error {
	as.SetStatus(stats.StatusConnecting)

	c, err := p.connect(acc)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() {
		c.Logout() //nolint:errcheck
	}()

	as.SetStatus(stats.StatusLoggingIn)
	if err := c.Login(acc.Email, acc.AppPassword); err != nil {
		return &AuthError{Wrapped: err}
	}
	al.Info("Logged in")

	folders, err := p.resolveFolders(c, acc, al)
	if err != nil {
		return fmt.Errorf("list folders: %w", err)
	}
	al.Info(fmt.Sprintf("Will process %d folder(s): %s", len(folders), strings.Join(folders, ", ")))

	for _, folder := range folders {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		as.SetFolder(folder)
		if err := p.processFolder(ctx, c, folder, as, al); err != nil {
			al.Error(fmt.Sprintf("Folder %q failed", folder), "error", err)
			// Continue with next folder rather than aborting account
		}
	}

	as.SetFolder("")
	if as.Status() != stats.StatusFailed {
		as.SetStatus(stats.StatusCompleted)
	}
	al.Info("Done", "marked", as.Processed(), "errors", as.Errors())
	return nil
}

func (p *Processor) connect(acc config.Account) (*client.Client, error) {
	addr := fmt.Sprintf("%s:%d", p.cfg.IMAPServer, p.cfg.IMAPPort)
	tlsCfg := &tls.Config{
		ServerName:         p.cfg.IMAPServer,
		InsecureSkipVerify: false,
		MinVersion:         tls.VersionTLS12,
	}

	c, err := client.DialTLS(addr, tlsCfg)
	if err != nil {
		return nil, err
	}
	c.Timeout = time.Duration(p.cfg.TimeoutSecs) * time.Second
	return c, nil
}

func (p *Processor) resolveFolders(c *client.Client, acc config.Account, al *logger.AccountLogger) ([]string, error) {
	// Per-account override
	if len(acc.Folders) > 0 {
		return acc.Folders, nil
	}
	// Global config override
	if !p.allFolders && len(p.cfg.Folders) > 0 {
		return p.cfg.Folders, nil
	}
	// Default: INBOX only
	if !p.allFolders {
		return []string{"INBOX"}, nil
	}

	// List all subscribed mailboxes
	mailboxes := make(chan *goimap.MailboxInfo, 20)
	done := make(chan error, 1)
	go func() {
		done <- c.List("", "*", mailboxes)
	}()

	var folders []string
	for mb := range mailboxes {
		folders = append(folders, mb.Name)
	}
	if err := <-done; err != nil {
		return nil, err
	}
	al.Debug(fmt.Sprintf("Found %d mailboxes", len(folders)))
	return folders, nil
}

func (p *Processor) processFolder(ctx context.Context, c *client.Client, folder string, as *stats.Account, al *logger.AccountLogger) error {
	mbox, err := c.Select(folder, false)
	if err != nil {
		return fmt.Errorf("SELECT %s: %w", folder, err)
	}

	if mbox.Messages == 0 {
		al.Debug("Empty folder — skipping", "folder", folder)
		return nil
	}

	as.SetStatus(stats.StatusSearching)

	criteria := goimap.NewSearchCriteria()
	criteria.WithoutFlags = []string{goimap.SeenFlag}

	seqNums, err := c.Search(criteria)
	if err != nil {
		return fmt.Errorf("SEARCH: %w", err)
	}

	unread := len(seqNums)
	if unread == 0 {
		al.Info(fmt.Sprintf("%-30s no unread messages", folder))
		return nil
	}

	al.Info(fmt.Sprintf("%-30s %d unread", folder, unread))
	as.AddTotal(int64(unread))
	as.SetStatus(stats.StatusMarking)

	if p.dryRun {
		al.Info("[DRY RUN] Would mark as read", "folder", folder, "count", unread)
		as.AddProcessed(int64(unread))
		return nil
	}

	batchSize := p.cfg.BatchSize
	for i := 0; i < len(seqNums); i += batchSize {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		end := i + batchSize
		if end > len(seqNums) {
			end = len(seqNums)
		}
		batch := seqNums[i:end]

		seqSet := new(goimap.SeqSet)
		seqSet.AddNum(batch...)

		storeItem := goimap.FormatFlagsOp(goimap.AddFlags, true)
		flags := []interface{}{goimap.SeenFlag}

		if err := c.Store(seqSet, storeItem, flags, nil); err != nil {
			as.AddErrors(int64(len(batch)))
			al.Warn("Batch STORE failed", "folder", folder, "batch_start", i, "error", err)
			// Attempt to re-select on connection error
			if isConnectionError(err) {
				return fmt.Errorf("connection lost during STORE: %w", err)
			}
			continue
		}

		as.AddProcessed(int64(len(batch)))
		al.Debug("Batch complete", "folder", folder, "processed", as.Processed(), "total", as.Total())
	}

	return nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Helpers
// ──────────────────────────────────────────────────────────────────────────────

// AuthError is returned when IMAP login is explicitly rejected — these should
// not be retried.
type AuthError struct {
	Wrapped error
}

func (e *AuthError) Error() string {
	return fmt.Sprintf("authentication failed: %v", e.Wrapped)
}
func (e *AuthError) Unwrap() error { return e.Wrapped }

func isAuthError(err error) bool {
	if err == nil {
		return false
	}
	var ae *AuthError
	if ok := isErrorType(err, &ae); ok {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "authentication failed") ||
		strings.Contains(msg, "invalid credentials") ||
		strings.Contains(msg, "bad login") ||
		strings.Contains(msg, "no such user")
}

func isConnectionError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection") ||
		strings.Contains(msg, "eof") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "timeout")
}

func isErrorType(err error, target interface{}) bool {
	// Simple type assertion helper
	switch t := target.(type) {
	case **AuthError:
		if e, ok := err.(*AuthError); ok {
			*t = e
			return true
		}
	}
	return false
}

// backoff returns exponential delay with jitter: 2s, 4s, 8s, …, capped at 60s.
func backoff(attempt int) time.Duration {
	base := math.Pow(2, float64(attempt)) * float64(time.Second)
	if base > float64(60*time.Second) {
		base = float64(60 * time.Second)
	}
	return time.Duration(base)
}
