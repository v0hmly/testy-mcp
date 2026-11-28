package session

import "golang.org/x/sys/unix"

const (
	terminalSetFlush = unix.TCSETSF
	terminalGet      = unix.TCGETS
	terminalSet      = unix.TCSETS
)
