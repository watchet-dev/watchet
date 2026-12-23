//go:build sftpserver

package sftptest

import (
	"io"
	"testing"
)

// NewServing starts a server that hands each SFTP session to serve, with the server's folder.
func NewServing(t testing.TB, behavior Behavior, serve func(dir string, channel io.ReadWriter)) *Server {
	return start(t, behavior, serve)
}
