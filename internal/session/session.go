// Package session configures a TestY instance and manages its CLI credentials.
package session

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/zalando/go-keyring"
	"golang.org/x/term"
)

const configName = "config.json"

type config struct {
	BaseURL    string    `json:"base_url"`
	Username   string    `json:"username,omitempty"`
	Expiration time.Time `json:"expiration_date,omitzero"`
	Credential string    `json:"credential_id,omitempty"`
}

var errNotInitialized = errors.New("TestY is not configured; run testy-mcp-server init first")

// Init selects the base URL. Selecting a different URL clears the active login.
func Init(rawURL string) error {
	baseURL, err := normalizeURL(rawURL)
	if err != nil {
		return err
	}
	dir, err := configDir()
	if err != nil {
		return err
	}
	return withConfigLock(dir, func() error {
		previous, err := loadConfig(dir)
		if err != nil && !errors.Is(err, errNotInitialized) {
			return err
		}
		if previous.BaseURL == baseURL {
			return nil
		}
		if err := saveConfig(dir, config{BaseURL: baseURL}); err != nil {
			return err
		}
		forget(dir, previous)
		return nil
	})
}

// Login obtains a fresh token and activates it after the token is in the keyring.
func Login(ctx context.Context, args []string, stdin *os.File, prompts io.Writer) error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	initial, err := loadConfig(dir)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(prompts, "TestY address:", initial.BaseURL); err != nil {
		return errors.New("cannot display the TestY address")
	}
	username, password, err := readCredentials(args, stdin, prompts)
	if err != nil {
		return err
	}
	next, token, err := obtainToken(ctx, initial.BaseURL, username, password)
	if err != nil {
		return err
	}
	if err := withConfigLock(dir, func() error {
		previous, err := loadConfig(dir)
		if err != nil {
			return err
		}
		if previous.BaseURL != initial.BaseURL {
			return errors.New("TestY address changed during login; run testy-mcp-server login again")
		}
		next.Credential = rand.Text()
		service, account := keyringKey(dir, next)
		if err := keyring.Set(service, account, token); err != nil {
			forget(dir, next)
			return errors.New("cannot store the TestY token; unlock your Keychain or Secret Service and retry login")
		}
		if err := saveConfig(dir, next); err != nil {
			forget(dir, next)
			return err
		}
		forget(dir, previous)
		return nil
	}); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(prompts, "Signed in as %q. Token expires at %s.\n", next.Username, next.Expiration.Format(time.RFC3339))
	return nil
}

// Current returns the configured base URL and unexpired token.
func Current() (baseURL, token string, err error) {
	dir, err := configDir()
	if err != nil {
		return "", "", err
	}
	if _, err := os.Stat(filepath.Join(dir, configName)); errors.Is(err, os.ErrNotExist) {
		return "", "", errNotInitialized
	}
	err = withConfigLock(dir, func() error {
		cfg, err := loadConfig(dir)
		if err != nil {
			return err
		}
		if cfg.Credential == "" || cfg.Username == "" {
			return errors.New("TestY login is required; run testy-mcp-server login")
		}
		if !cfg.Expiration.After(time.Now()) {
			return errors.New("TestY login has expired; run testy-mcp-server login")
		}
		service, account := keyringKey(dir, cfg)
		secret, err := keyring.Get(service, account)
		if errors.Is(err, keyring.ErrNotFound) || (err == nil && secret == "") {
			return errors.New("TestY token was not found in the keyring; run testy-mcp-server login")
		}
		if err != nil {
			return errors.New("cannot read the TestY token; unlock your Keychain or Secret Service and retry")
		}
		if !validToken(secret) {
			return errors.New("TestY token in the keyring is invalid; run testy-mcp-server login")
		}
		baseURL, token = cfg.BaseURL, secret
		return nil
	})
	return baseURL, token, err
}

func normalizeURL(rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(rawURL, "#") {
		return "", errors.New("enter a TestY base URL without credentials, a query, or a fragment")
	}
	host := u.Hostname()
	if u.Scheme != "https" && (u.Scheme != "http" || (!strings.EqualFold(host, "localhost") && !net.ParseIP(host).IsLoopback())) {
		return "", errors.New("TestY requires HTTPS, except for HTTP loopback addresses")
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	return u.String(), nil
}

func configDir() (string, error) {
	dir := os.Getenv("TESTY_CONFIG_DIR")
	if dir == "" {
		parent, err := os.UserConfigDir()
		if err != nil {
			return "", errors.New("cannot locate the user configuration directory; set TESTY_CONFIG_DIR")
		}
		dir = filepath.Join(parent, "testy-mcp")
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", errors.New("cannot resolve the TestY configuration directory")
	}
	return absolute, nil
}

func loadConfig(dir string) (config, error) {
	var cfg config
	data, err := os.ReadFile(filepath.Join(dir, configName))
	if errors.Is(err, os.ErrNotExist) {
		return cfg, errNotInitialized
	}
	if err != nil {
		return cfg, errors.New("cannot read TestY configuration; check configuration directory permissions")
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, errors.New("invalid TestY configuration; repair or remove config.json and run testy-mcp-server init")
	}
	baseURL, err := normalizeURL(cfg.BaseURL)
	if err != nil {
		return cfg, errors.New("invalid TestY address in config.json; repair or remove it and run testy-mcp-server init")
	}
	cfg.BaseURL = baseURL
	return cfg, nil
}

func withConfigLock(dir string, action func() error) error {
	const lockError = "cannot lock the TestY configuration; check configuration directory permissions"
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New(lockError)
	}
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return errors.New(lockError)
	}
	defer f.Close()
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		return errors.New(lockError)
	}
	return action()
}

func saveConfig(dir string, cfg config) error {
	const writeError = "cannot save TestY configuration; check configuration directory permissions"
	file, err := os.CreateTemp(dir, ".testy-config-*")
	if err != nil {
		return errors.New(writeError)
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := json.NewEncoder(file).Encode(cfg); err != nil {
		return errors.New(writeError)
	}
	if err := file.Sync(); err != nil {
		return errors.New(writeError)
	}
	if err := file.Close(); err != nil {
		return errors.New(writeError)
	}
	if err := os.Rename(file.Name(), filepath.Join(dir, configName)); err != nil {
		return errors.New(writeError)
	}
	return nil
}

func keyringKey(dir string, cfg config) (service, account string) {
	service = fmt.Sprintf("testy-mcp:%x", sha256.Sum256([]byte(dir)))
	value, _ := json.Marshal([3]string{cfg.BaseURL, cfg.Username, cfg.Credential})
	account = fmt.Sprintf("%x", sha256.Sum256(value))
	return service, account
}

func forget(dir string, cfg config) {
	if cfg.Credential != "" {
		service, account := keyringKey(dir, cfg)
		_ = keyring.Delete(service, account)
	}
}

func readCredentials(args []string, stdin *os.File, prompts io.Writer) (username, password string, err error) {
	flags := flag.NewFlagSet("login", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&username, "username", "", "")
	passwordStdin := flags.Bool("password-stdin", false, "")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return "", "", errors.New("use testy-mcp-server login [--username USER [--password-stdin]]")
	}
	username = strings.TrimSpace(username)
	if *passwordStdin && username == "" {
		return "", "", errors.New("--password-stdin requires --username")
	}
	if *passwordStdin {
		password, err = readLine(bufio.NewReaderSize(stdin, 64*1024))
	} else {
		fd := int(stdin.Fd())
		if !term.IsTerminal(fd) {
			return "", "", errors.New("login requires a terminal or --username USER --password-stdin")
		}
		if username == "" {
			if _, err := fmt.Fprint(prompts, "TestY username: "); err != nil {
				return "", "", errors.New("cannot display the TestY username prompt")
			}
			name, err := readLine(bufio.NewReaderSize(stdin, 64*1024))
			if err != nil {
				return "", "", errors.New("cannot read the TestY username")
			}
			username = strings.TrimSpace(name)
		}
		if _, err := fmt.Fprint(prompts, "TestY password: "); err != nil {
			return "", "", errors.New("cannot display the TestY password prompt")
		}
		secret, readErr := term.ReadPassword(fd)
		_, _ = fmt.Fprintln(prompts)
		password, err = string(secret), readErr
	}
	if err != nil {
		return "", "", errors.New("cannot read the TestY password")
	}
	if username == "" || password == "" {
		return "", "", errors.New("TestY username and password are required")
	}
	return username, password, nil
}

func readLine(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadSlice('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return string(bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))), nil
}

func obtainToken(ctx context.Context, baseURL, username, password string) (config, string, error) {
	var empty config
	body, err := json.Marshal(struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}{username, password})
	if err != nil {
		return empty, "", errors.New("cannot encode TestY login credentials")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/token/obtain/", bytes.NewReader(body))
	if err != nil {
		return empty, "", errors.New("cannot prepare the TestY token request; check the configured address")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	client := http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return empty, "", errors.New("cannot reach TestY; check the configured address, network, and TLS certificate")
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode >= 300 && response.StatusCode < 400:
		return empty, "", errors.New("TestY redirected the login request; use testy-mcp-server init with the final base address")
	case response.StatusCode == http.StatusBadRequest || response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return empty, "", errors.New("TestY rejected login; check your username, password, and account access")
	case response.StatusCode == http.StatusNotFound:
		return empty, "", errors.New("TestY token endpoint was not found; verify the base address with testy-mcp-server init")
	case response.StatusCode == http.StatusTooManyRequests:
		return empty, "", errors.New("TestY limited login attempts; wait and try again")
	case response.StatusCode < 200 || response.StatusCode >= 300:
		return empty, "", fmt.Errorf("TestY login returned HTTP %d; check the instance and try again", response.StatusCode)
	}
	var result struct {
		Token      string    `json:"token"`
		Expiration time.Time `json:"expiration_date"`
	}
	const maxResponse = 1024 * 1024
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse || json.Unmarshal(data, &result) != nil || !validToken(result.Token) {
		return empty, "", errors.New("TestY returned an invalid token response; check the instance version and address")
	}
	if !result.Expiration.After(time.Now()) {
		return empty, "", errors.New("TestY returned an expired token; check the instance clock and token policy")
	}
	return config{BaseURL: baseURL, Username: username, Expiration: result.Expiration}, result.Token, nil
}

func validToken(token string) bool {
	return token != "" && strings.IndexFunc(token, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) == -1
}
