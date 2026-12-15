package session

import "golang.org/x/sys/unix"

const (
	terminalSetFlush = unix.TIOCSETAF
	terminalGet      = unix.TIOCGETA
	terminalSet      = unix.TIOCSETA
)
