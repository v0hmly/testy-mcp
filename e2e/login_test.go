//go:build e2e

package e2e

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

func testInteractiveLogin(t *testing.T, f *fixture, username, password string) {
	t.Helper()
	t.Run("credentials entered on terminal", func(t *testing.T) {
		dir := t.TempDir()
		f.cli(t, dir, "", true, "init", f.base)
		login := startTTYLogin(t, f, dir)
		login.until(t, "TestY username: ")
		login.write(t, username+"\n")
		login.until(t, "TestY password: ")
		login.write(t, password+"\n")
		login.finish(t, true)
		if output := login.output.String(); strings.Contains(output, password) ||
			!strings.Contains(output, "TestY address: "+f.base) ||
			!strings.Contains(output, "Signed in as \""+username+"\"") ||
			!strings.Contains(output, "Token expires at ") {
			t.Fatal("unexpected interactive login output")
		}
		checkLoginSession(t, f, dir)
	})

	for _, interrupt := range []struct {
		name     string
		password bool
		signal   syscall.Signal
	}{
		{name: "Ctrl+C at password", password: true},
		{name: "SIGTERM at password", password: true, signal: syscall.SIGTERM},
		{name: "SIGTERM at username", signal: syscall.SIGTERM},
	} {
		t.Run(interrupt.name, func(t *testing.T) {
			dir := f.login(t, username, password)
			login := startTTYLogin(t, f, dir)
			login.until(t, "TestY username: ")
			if interrupt.password {
				login.write(t, username+"\n")
				login.until(t, "TestY password: ")
			}
			if interrupt.signal != 0 {
				if interrupt.password {
					login.write(t, "unfinished-secret")
				}
				if err := login.cmd.Process.Signal(interrupt.signal); err != nil {
					t.Fatal(err)
				}
			} else {
				login.write(t, "\x03")
			}
			login.finish(t, false)
			if output := login.output.String(); strings.Contains(output, password) || strings.Contains(output, "unfinished-secret") ||
				strings.Contains(output, "Signed in") || !strings.Contains(output, "canceled") {
				t.Fatal("unexpected canceled login output")
			}
			if interrupt.signal != 0 && interrupt.password {
				login.checkInputFlushed(t)
			}
			checkLoginSession(t, f, dir)
		})
	}
}

func checkLoginSession(t *testing.T, f *fixture, dir string) {
	t.Helper()
	s := f.connect(t, dir)
	if _, err := s.ListTools(t.Context(), &mcp.ListToolsParams{}); err != nil {
		t.Fatalf("saved profile cannot start the MCP server: %v", err)
	}
}

type ttyLogin struct {
	cmd           *exec.Cmd
	master, slave *os.File
	initialState  *term.State
	done          chan error
	output        bytes.Buffer
}

func startTTYLogin(t *testing.T, f *fixture, dir string) *ttyLogin {
	t.Helper()
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = master.Close()
		_ = slave.Close()
	})
	login := &ttyLogin{master: master, slave: slave, done: make(chan error, 1)}
	login.initialState = login.terminalState(t)
	login.cmd = exec.CommandContext(t.Context(), f.binary, "login")
	login.cmd.Env = append(os.Environ(), "TESTY_CONFIG_DIR="+dir)
	login.cmd.Stdin, login.cmd.Stdout, login.cmd.Stderr = slave, slave, slave
	login.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := login.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		login.done <- login.cmd.Wait()
		close(login.done)
	}()
	t.Cleanup(func() {
		_ = login.cmd.Process.Kill()
		<-login.done
	})
	return login
}

func (l *ttyLogin) until(t *testing.T, prompt string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(l.output.String(), prompt) && time.Now().Before(deadline) {
		l.read(t, 50)
	}
	if !strings.Contains(l.output.String(), prompt) {
		t.Fatalf("did not reach expected prompt %q", prompt)
	}
	if prompt == "TestY password: " && reflect.DeepEqual(l.initialState, l.terminalState(t)) {
		t.Fatal("terminal settings did not change at the password prompt")
	}
}

func (l *ttyLogin) write(t *testing.T, text string) {
	t.Helper()
	if _, err := l.master.WriteString(text); err != nil {
		t.Fatal("could not write to login PTY")
	}
}

func (l *ttyLogin) finish(t *testing.T, success bool) {
	t.Helper()
	select {
	case err := <-l.done:
		var exit *exec.ExitError
		if success != (err == nil) || (!success && (!errors.As(err, &exit) || exit.ExitCode() != 1)) {
			t.Fatalf("unexpected login exit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("login did not exit promptly")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && l.read(t, 50) {
	}
	if !reflect.DeepEqual(l.initialState, l.terminalState(t)) {
		t.Fatal("login did not restore the terminal settings")
	}
}

func (l *ttyLogin) read(t *testing.T, timeout int) bool {
	t.Helper()
	fd := int(l.master.Fd())
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, timeout)
	if errors.Is(err, unix.EINTR) {
		return true
	}
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 || fds[0].Revents&unix.POLLIN == 0 {
		return false
	}
	var buffer [4096]byte
	count, err := unix.Read(fd, buffer[:])
	if errors.Is(err, unix.EINTR) {
		return true
	}
	if err != nil {
		t.Fatal("could not read from login PTY")
	}
	l.output.Write(buffer[:count])
	return count > 0
}

func (l *ttyLogin) terminalState(t *testing.T) *term.State {
	t.Helper()
	state, err := term.GetState(int(l.master.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func (l *ttyLogin) checkInputFlushed(t *testing.T) {
	t.Helper()
	l.write(t, "\n")
	fd := int(l.slave.Fd())
	ready := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		n, err := unix.Poll(ready, 1000)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || n != 1 || ready[0].Revents&unix.POLLIN == 0 {
			t.Fatal("could not verify the terminal input after cancellation")
		}
		break
	}
	var input [64]byte
	n, err := unix.Read(fd, input[:])
	if err != nil || n != 1 || input[0] != '\n' {
		t.Fatal("canceled login left hidden input queued on the terminal")
	}
}
