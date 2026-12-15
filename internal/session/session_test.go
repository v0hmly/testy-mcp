package session

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

func loginInput(t *testing.T, password string) *os.File {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "input")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	if _, err := file.WriteString(password + "\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestFailedLoginPreservesSession(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	t.Setenv("TESTY_CONFIG_DIR", dir)

	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/testy/api/token/obtain/" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
			return
		}
		var credentials map[string]string
		if err := json.NewDecoder(r.Body).Decode(&credentials); err != nil {
			t.Error(err)
		}
		if credentials["username"] != "alice" || credentials["password"] != "password with spaces " {
			t.Error("credentials did not match")
		}
		if fail.Load() {
			w.WriteHeader(401)
			_, _ = io.WriteString(w, "sensitive provider response")
			return
		}
		_, _ = io.WriteString(w, `{"token":"example-token","expiration_date":"2099-01-01T00:00:00Z"}`)
	}))
	defer server.Close()

	addr := server.URL + "/testy"
	if err := Init(addr); err != nil {
		t.Fatal(err)
	}
	args := []string{"--username", "alice", "--password-stdin"}
	var output bytes.Buffer
	if err := Login(context.Background(), args, loginInput(t, "password with spaces "), &output); err != nil {
		t.Fatal(err)
	}
	notice := output.String()
	if !strings.HasPrefix(notice, "TestY address: "+addr+"\n") || !strings.Contains(notice, "alice") || !strings.Contains(notice, "2099-01-01T00:00:00Z") {
		t.Fatalf("missing address, username, or expiry in login output: %q", notice)
	}
	if strings.Contains(notice, "example-token") || strings.Contains(notice, "password with spaces") {
		t.Fatal("login output contains credentials")
	}
	fail.Store(true)
	if err := Login(context.Background(), args, loginInput(t, "password with spaces "), io.Discard); err == nil || strings.Contains(err.Error(), "sensitive provider response") {
		t.Fatalf("expected safe login rejection, got %v", err)
	}
	url, token, err := Current()
	if err != nil || url != addr || token != "example-token" {
		t.Fatalf("previous session changed (url=%q, err=%v)", url, err)
	}
	config, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(config), "example-token") || strings.Contains(string(config), "password with spaces") {
		t.Fatal("config contains credentials")
	}
}

func TestLoginDoesNotFollowCredentialRedirect(t *testing.T) {
	keyring.MockInit()
	t.Setenv("TESTY_CONFIG_DIR", t.TempDir())

	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed.Store(true)
		w.WriteHeader(401)
	}))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/private-redirect", http.StatusTemporaryRedirect)
	}))
	defer server.Close()

	if err := Init(server.URL); err != nil {
		t.Fatal(err)
	}
	err := Login(context.Background(), []string{"--username", "alice", "--password-stdin"}, loginInput(t, "dummy"), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "redirected") || strings.Contains(err.Error(), target.URL) {
		t.Fatalf("expected a safe redirect error, got %v", err)
	}
	if followed.Load() {
		t.Fatal("the credential request followed the redirect")
	}
}

func TestConfigDirectoriesIsolateStoredSessions(t *testing.T) {
	keyring.MockInit()
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Password string }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"token": input.Password + "-token", "expiration_date": "2099-01-01T00:00:00Z",
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	dirs := []string{t.TempDir(), t.TempDir()}
	for i, password := range []string{"first", "second"} {
		t.Setenv("TESTY_CONFIG_DIR", dirs[i])
		if err := Init(server.URL); err != nil {
			t.Fatal(err)
		}
		args := []string{"--username", "alice", "--password-stdin"}
		if err := Login(context.Background(), args, loginInput(t, password), io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TESTY_CONFIG_DIR", dirs[0])
	_, token, err := Current()
	if err != nil || token != "first-token" {
		t.Fatalf("first config lost its own session: %v", err)
	}
	if err := Init("http://example.com"); err == nil {
		t.Fatal("accepted a cleartext remote address")
	}
	_, token, err = Current()
	if err != nil || token != "first-token" {
		t.Fatalf("invalid address changed active session: %v", err)
	}
	if err := Init("https://example.com"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Current(); err == nil {
		t.Fatal("old token remained active at a different address")
	}
}

func TestInitPreservesEncodedPathSeparator(t *testing.T) {
	t.Setenv("TESTY_CONFIG_DIR", t.TempDir())
	if err := Init("https://example.test/test%2F/"); err != nil {
		t.Fatal(err)
	}
	var stored struct {
		BaseURL string `json:"base_url"`
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("TESTY_CONFIG_DIR"), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.BaseURL != "https://example.test/test%2F" {
		t.Fatalf("unexpected normalized base URL %q", stored.BaseURL)
	}
}

func TestPasswordStdinCancellation(t *testing.T) {
	for _, tc := range []struct{ name, partial string }{{"empty", ""}, {"partial", "incomplete"}} {
		t.Run(tc.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			defer w.Close()
			if _, err := io.WriteString(w, tc.partial); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, _, err := readCredentials(ctx, []string{"--username", "fixture", "--password-stdin"}, r, io.Discard)
				done <- err
			}()
			select {
			case err := <-done:
				if err != context.DeadlineExceeded {
					t.Fatalf("expected deadline, got %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("password reader blocked after cancellation")
			}
		})
	}
}
