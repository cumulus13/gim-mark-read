package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Account represents a single Gmail account entry.
type Account struct {
	// Name is a human-readable label shown in the dashboard.
	Name string `yaml:"name"`
	// Email is the full Gmail address used for IMAP login.
	Email string `yaml:"email"`
	// AppPassword is a 16-character Google app-specific password.
	AppPassword string `yaml:"app_password"`
	// Enabled defaults to true when omitted.
	Enabled *bool `yaml:"enabled"`
	// Folders overrides the global folder list for this account.
	Folders []string `yaml:"folders,omitempty"`
}

func (a Account) IsEnabled() bool {
	return a.Enabled == nil || *a.Enabled
}

// Global is the top-level configuration file structure.
type Global struct {
	Accounts []Account `yaml:"accounts"`

	// MaxConnections controls concurrent IMAP sessions (default: 3).
	MaxConnections int `yaml:"max_connections"`
	// TimeoutSecs is the per-operation IMAP timeout in seconds (default: 60).
	TimeoutSecs int `yaml:"timeout_secs"`
	// MaxRetries is the number of retry attempts per account (default: 3).
	MaxRetries int `yaml:"max_retries"`
	// BatchSize controls how many messages are flagged in one STORE command (default: 500).
	BatchSize int `yaml:"batch_size"`
	// IMAPServer overrides the default Gmail server.
	IMAPServer string `yaml:"imap_server"`
	// IMAPPort overrides the default port 993.
	IMAPPort int `yaml:"imap_port"`
	// Folders is the default list of mailbox folders to process.
	// When empty (and --all-folders is false), only INBOX is processed.
	Folders []string `yaml:"folders"`
}

func (g *Global) EnabledAccounts() []Account {
	var out []Account
	for _, a := range g.Accounts {
		if a.IsEnabled() {
			out = append(out, a)
		}
	}
	return out
}

func (g *Global) Validate() error {
	var errs []string

	if g.MaxConnections < 1 {
		errs = append(errs, "max_connections must be >= 1")
	}
	if g.MaxConnections > 20 {
		errs = append(errs, "max_connections > 20 is likely to hit Gmail rate limits")
	}
	if g.TimeoutSecs < 10 {
		errs = append(errs, "timeout_secs must be >= 10")
	}
	if g.BatchSize < 1 {
		errs = append(errs, "batch_size must be >= 1")
	}
	if g.MaxRetries < 0 {
		errs = append(errs, "max_retries must be >= 0")
	}

	seen := map[string]bool{}
	for i, a := range g.Accounts {
		if a.Email == "" {
			errs = append(errs, fmt.Sprintf("account[%d] missing email", i))
		}
		if a.AppPassword == "" {
			errs = append(errs, fmt.Sprintf("account[%d] (%s) missing app_password", i, a.Email))
		}
		if !strings.Contains(a.Email, "@") {
			errs = append(errs, fmt.Sprintf("account[%d] email %q looks invalid", i, a.Email))
		}
		if seen[a.Email] {
			errs = append(errs, fmt.Sprintf("duplicate account email: %s", a.Email))
		}
		seen[a.Email] = true
	}

	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// Load reads and parses the YAML config file, applying sensible defaults.
func Load(path string) (*Global, error) {
	cfg := &Global{
		MaxConnections: 3,
		TimeoutSecs:    60,
		MaxRetries:     3,
		BatchSize:      500,
		IMAPServer:     "imap.gmail.com",
		IMAPPort:       993,
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("cannot parse %s: %w", path, err)
	}

	// Apply defaults to each account
	for i := range cfg.Accounts {
		a := &cfg.Accounts[i]
		if a.Name == "" {
			a.Name = a.Email
		}
		if len(a.Folders) == 0 {
			a.Folders = cfg.Folders
		}
	}

	return cfg, nil
}

// WriteExample writes a sample config.yaml to the given path.
func WriteExample(path string) error {
	example := `# gmail-mark-read configuration
accounts:
  - name: "Work Gmail"
    email: "work@gmail.com"
    app_password: "xxxx xxxx xxxx xxxx"   # 16-char Google App Password
    enabled: true

  - name: "Personal Gmail"
    email: "personal@gmail.com"
    app_password: "xxxx xxxx xxxx xxxx"
    enabled: true
    # folders: ["INBOX", "[Gmail]/Spam"]   # per-account override

# Global settings
max_connections: 3     # concurrent IMAP sessions
timeout_secs: 60       # per-operation timeout
max_retries: 3         # retry attempts on transient errors
batch_size: 500        # messages per STORE command

# Default folders (leave empty for INBOX only, or use --all-folders flag)
# folders:
#   - "INBOX"
#   - "[Gmail]/Spam"
`
	return os.WriteFile(path, []byte(example), 0600)
}
