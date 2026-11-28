package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/sys/unix"
)

func readTerminalCredentials(ctx context.Context, fd int, prompts io.Writer, username string) (name, password string, err error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	state, err := unix.IoctlGetTermios(fd, terminalGet)
	if err != nil {
		return "", "", errors.New("login requires a terminal or --username USER --password-stdin")
	}
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil || unix.SetNonblock(fd, true) != nil {
		return "", "", errors.New("cannot prepare the login terminal")
	}
	defer func() {
		for {
			_, restoreErr := unix.FcntlInt(uintptr(fd), unix.F_SETFL, flags)
			if errors.Is(restoreErr, unix.EINTR) {
				continue
			}
			if restoreErr != nil && err == nil {
				err = errors.New("cannot restore login terminal flags")
			}
			break
		}
	}()

	if username == "" {
		username, err = terminalPrompt(ctx, fd, prompts, "username")
		if err != nil {
			return "", "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	noEcho := *state
	noEcho.Lflag &^= unix.ECHO | unix.ECHONL
	noEcho.Lflag |= unix.ICANON | unix.ISIG
	defer func() {
		restoreRequest := uint(terminalSet)
		if ctx.Err() != nil {
			// Discard partially typed hidden input before returning to the shell.
			restoreRequest = terminalSetFlush
		}
		for {
			restoreErr := unix.IoctlSetTermios(fd, restoreRequest, state)
			if errors.Is(restoreErr, unix.EINTR) {
				continue
			}
			if restoreErr != nil && err == nil {
				err = errors.New("cannot restore login terminal settings")
			}
			break
		}
	}()
	if err := unix.IoctlSetTermios(fd, terminalSet, &noEcho); err != nil {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		return "", "", errors.New("cannot disable login terminal echo")
	}
	password, err = terminalPrompt(ctx, fd, prompts, "password")
	_, _ = fmt.Fprintln(prompts)
	return strings.TrimSpace(username), password, err
}

func terminalPrompt(ctx context.Context, fd int, prompts io.Writer, field string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if _, err := fmt.Fprintf(prompts, "TestY %s: ", field); err != nil {
		return "", fmt.Errorf("cannot display the TestY %s prompt", field)
	}
	line, err := readTerminalLine(ctx, fd)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("cannot read the TestY %s", field)
	}
	return line, nil
}

// A nonblocking read avoids waiting for another line if a terminal signal
// discards queued input between Poll and Read.
func readTerminalLine(ctx context.Context, fd int) (string, error) {
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	var line [4096]byte
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := unix.Poll(poll, 50)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return "", err
		}
		if n == 0 {
			continue
		}
		n, err = unix.Read(fd, line[:])
		if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) {
			continue
		}
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "", io.EOF
		}
		return strings.TrimSuffix(strings.TrimSuffix(string(line[:n]), "\n"), "\r"), nil
	}
}
