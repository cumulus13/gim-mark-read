// File: cmd\mark-read\main.go
// Author: Hadi Cahyadi <cumulus13@gmail.com>
// Date: 2026-08-24
// Description: 
// License: MIT

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cumulus13/gmail-mark-read/internal/config"
	"github.com/cumulus13/gmail-mark-read/internal/imap"
	"github.com/cumulus13/gmail-mark-read/internal/logger"
	"github.com/cumulus13/gmail-mark-read/internal/stats"
)

const version = "2.0.0"

func main() {
	var (
		configPath = flag.String("config", "config.yaml", "Path to configuration file")
		dryRun     = flag.Bool("dry-run", false, "Simulate without making changes")
		verbose    = flag.Bool("verbose", false, "Enable verbose/debug logging")
		noColor    = flag.Bool("no-color", false, "Disable color output")
		allFolders = flag.Bool("all-folders", false, "Process all folders, not just INBOX")
		logFile    = flag.String("log-file", "", "Write log output to this file (keeps dashboard clean)")
		showVer    = flag.Bool("version", false, "Show version and exit")
	)
	flag.Parse()

	if *showVer {
		fmt.Printf("gmail-mark-read v%s\n", version)
		os.Exit(0)
	}

	// Logger: redirect to file if requested, otherwise stderr
	log := logger.New(*verbose, *noColor)
	if *logFile != "" {
		f, err := os.OpenFile(*logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			fmt.Fprintf(os.Stderr, "cannot open log file %s: %v\n", *logFile, err)
			os.Exit(1)
		}
		defer f.Close()
		log = logger.NewToWriter(*verbose, true, f)
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatal("Config error", "error", err)
	}
	if err := cfg.Validate(); err != nil {
		log.Fatal("Config validation failed", "error", err)
	}

	enabled := cfg.EnabledAccounts()
	if len(enabled) == 0 {
		log.Fatal("No enabled accounts found in config")
	}

	log.Info(fmt.Sprintf("gmail-mark-read v%s", version))
	if *dryRun {
		log.Warn("DRY RUN MODE — no changes will be made")
	}
	log.Info(fmt.Sprintf("Processing %d account(s)", len(enabled)),
		"max_connections", cfg.MaxConnections,
		"max_retries", cfg.MaxRetries,
		"all_folders", *allFolders,
	)

	// Context + graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigChan
		log.Warn(fmt.Sprintf("Received %s — shutting down gracefully...", sig))
		cancel()
		time.AfterFunc(10*time.Second, func() {
			log.Error("Forced exit after timeout")
			os.Exit(2)
		})
	}()

	// Build global stats and PRE-REGISTER all accounts BEFORE starting the
	// dashboard so that the row count is fixed on the very first frame.
	gs := stats.NewGlobal(len(enabled))
	for _, acc := range enabled {
		gs.Register(acc.Name, acc.Email)
	}

	// Now it is safe to start the dashboard — row count will never change
	stopDash := gs.StartDashboard(ctx)

	// Run processor (it will look up already-registered Account objects)
	processor := imap.NewProcessor(cfg, log, *dryRun, *allFolders)
	results := processor.Run(ctx, enabled, gs)

	// Stop dashboard, final render
	close(stopDash)
	time.Sleep(150 * time.Millisecond)
	gs.PrintFinal()

	// Post-run summary (goes to logger/stderr, after dashboard)
	log.Info("━━━ Final Summary ━━━")
	exitCode := 0
	for _, r := range results {
		if r.Err != nil {
			log.Error(fmt.Sprintf("FAILED  %s: %v", r.Name, r.Err))
			exitCode = 1
		} else {
			if as := gs.Get(r.Name); as != nil {
				log.Info(fmt.Sprintf("OK      %s: %d marked as read", r.Name, as.Processed()))
			}
		}
	}

	if exitCode == 0 {
		log.Info("All accounts processed successfully")
	} else {
		log.Error("Some accounts encountered errors")
	}
	os.Exit(exitCode)
}
