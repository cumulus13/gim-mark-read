# gmail-mark-read

A production-ready CLI tool to mark all unread Gmail messages as read across multiple accounts simultaneously, using IMAP.

## Features

- **Multi-account** — process any number of Gmail accounts concurrently
- **Dry-run mode** — preview what would be changed without touching anything
- **Live dashboard** — real-time progress per account with a progress bar
- **Resilient** — exponential backoff retries; auth failures are never retried
- **Graceful shutdown** — Ctrl+C drains active accounts cleanly
- **Configurable folders** — INBOX only, a named list, or every mailbox (`--all-folders`)
- **Batched STORE** — large inboxes processed in configurable chunks (default 500)
- **TLS 1.2+** enforced; no insecure options

## Quick Start

```bash
# 1. Clone and build
git clone https://github.com/cumulus13/gmail-mark-read
cd gmail-mark-read
make build

# 2. Create your config (copy example and fill in credentials)
cp config.example.yaml config.yaml
$EDITOR config.yaml

# 3. Dry run first (no changes made)
./gmail-mark-read --dry-run

# 4. Run for real
./gmail-mark-read
```

## Google App Password

This tool uses Gmail's IMAP interface with an **App Password** (not your account password).

1. Enable 2-Step Verification on your Google Account
2. Go to [myaccount.google.com/apppasswords](https://myaccount.google.com/apppasswords)
3. Create a password for "Mail" → copy the 16-character code into `app_password`

## Configuration

```yaml
accounts:
  - name: "Work"
    email: "work@gmail.com"
    app_password: "xxxx xxxx xxxx xxxx"
    enabled: true

max_connections: 3   # concurrent IMAP sessions
timeout_secs: 60
max_retries: 3
batch_size: 500
```

See `config.example.yaml` for the full reference.

## CLI Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--config` | `config.yaml` | Path to config file |
| `--dry-run` | `false` | Simulate — no changes made |
| `--verbose` | `false` | Show debug log output |
| `--all-folders` | `false` | Process every subscribed mailbox |
| `--no-color` | `false` | Disable ANSI color output |
| `--version` | — | Print version and exit |

## Building Release Binaries

```bash
make release
# Outputs to dist/ for Linux (amd64/arm64), macOS (amd64/arm64), Windows
```

## Architecture

```
cmd/mark-read/main.go        — entry point, flag parsing, signal handling
internal/config/config.go    — YAML config loading + validation
internal/imap/processor.go   — IMAP session management, STORE logic
internal/stats/stats.go      — per-account metrics + live terminal dashboard
internal/logger/logger.go    — leveled, colored structured logger
```

## 👤 Author
        
[Hadi Cahyadi](mailto:cumulus13@gmail.com)
    

[![Buy Me a Coffee](https://www.buymeacoffee.com/assets/img/custom_images/orange_img.png)](https://www.buymeacoffee.com/cumulus13)

[![Donate via Ko-fi](https://ko-fi.com/img/githubbutton_sm.svg)](https://ko-fi.com/cumulus13)
 
[Support me on Patreon](https://www.patreon.com/cumulus13)