// Package sftp is the hub's client for backup storage on SFTP servers (S19-SSH-*). The servers belong to
// workspaces, so nothing they send is trusted.
package sftp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/watchet-dev/watchet/internal/clock"
)

// handshakeLimit bounds the key exchange and the sign-in.
const handshakeLimit = 20 * time.Second

// Dial opens the TCP connection of an SSH session.
type Dial func(ctx context.Context, network, address string) (net.Conn, error)

// Config is a server and how to sign in: with PrivateKey when it is set, else with Password.
type Config struct {
	Host, User string
	Port       int
	// HostKey is the pinned host key, written as in an authorized_keys file.
	HostKey    string
	Password   string
	PrivateKey string
}

func (c Config) address() string { return net.JoinHostPort(c.Host, strconv.Itoa(c.Port)) }

// hostKeyTypes maps the host key types the client takes to their signature algorithms, the preferred type first.
var hostKeyTypes = []struct {
	name       string
	algorithms []string
}{
	{ssh.KeyAlgoED25519, []string{ssh.KeyAlgoED25519}},
	{ssh.KeyAlgoECDSA256, []string{ssh.KeyAlgoECDSA256}},
	{ssh.KeyAlgoECDSA384, []string{ssh.KeyAlgoECDSA384}},
	{ssh.KeyAlgoECDSA521, []string{ssh.KeyAlgoECDSA521}},
	{ssh.KeyAlgoRSA, []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}},
}

// ParseHostKey reads a pinned host key; ok is false for anything but one key of a known type without a comment.
func ParseHostKey(text string) (key ssh.PublicKey, ok bool) {
	if len(text) > 4096 {
		return nil, false
	}
	key, comment, options, rest, err := ssh.ParseAuthorizedKey([]byte(text))
	if err != nil || comment != "" || len(options) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, false
	}
	return key, hostKeyAlgorithms(key.Type()) != nil
}

func hostKeyAlgorithms(keyType string) []string {
	for _, known := range hostKeyTypes {
		if known.name == keyType {
			return known.algorithms
		}
	}
	return nil
}

// FormatKey writes a public key as in an authorized_keys file, without a comment.
func FormatKey(key ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

// NewKey makes an Ed25519 key pair: the private key for Config.PrivateKey and the public one for the server.
func NewKey() (private, public string, err error) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		return "", "", err
	}
	signer, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(block)), FormatKey(signer), nil
}

// modern leaves out the algorithms on SHA-1 (S19-SSH-2).
func modern(algorithms []string) []string {
	return slices.DeleteFunc(slices.Clone(algorithms), func(name string) bool {
		return strings.Contains(name, "sha1") || name == ssh.KeyAlgoRSA
	})
}

func clientConfig(user string, hostKeys []string, check ssh.HostKeyCallback, auth []ssh.AuthMethod) *ssh.ClientConfig {
	supported := ssh.SupportedAlgorithms()
	return &ssh.ClientConfig{
		Config: ssh.Config{
			KeyExchanges: modern(supported.KeyExchanges), Ciphers: modern(supported.Ciphers), MACs: modern(supported.MACs),
		},
		User: user, Auth: auth, HostKeyCallback: check, HostKeyAlgorithms: hostKeys,
		ClientVersion: "SSH-2.0-Watchet",
	}
}

var errKeyRead = errors.New("host key read")

// HostKey reads a server's host key and leaves before the sign-in (S19-SSH-1).
func HostKey(ctx context.Context, host string, port int, dial Dial) (ssh.PublicKey, error) {
	var found ssh.PublicKey
	var algorithms []string
	for _, known := range hostKeyTypes {
		algorithms = append(algorithms, known.algorithms...)
	}
	check := func(_ string, _ net.Addr, key ssh.PublicKey) error {
		found = key
		return errKeyRead
	}
	target := Config{Host: host, Port: port}
	conn, _, _, err := connect(ctx, target.address(), clientConfig("watchet", algorithms, check, nil), dial)
	if found != nil {
		return found, nil
	}
	if err == nil {
		_ = conn.Close()
		return nil, &ConnError{errClosed}
	}
	return nil, handshakeError(err)
}

// connect makes the TCP connection and the SSH handshake.
func connect(ctx context.Context, address string, config *ssh.ClientConfig, dial Dial) (ssh.Conn, <-chan ssh.NewChannel, <-chan *ssh.Request, error) {
	raw, err := dial(ctx, "tcp", address)
	if err != nil {
		return nil, nil, nil, &ConnError{err}
	}
	if err := raw.SetDeadline(clock.Real().Now().Add(handshakeLimit)); err != nil {
		return nil, nil, nil, errors.Join(&ConnError{err}, raw.Close())
	}
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	conn, channels, requests, err := ssh.NewClientConn(raw, address, config)
	if !stop() {
		_ = raw.Close()
		return nil, nil, nil, &ConnError{ctx.Err()}
	}
	if err != nil {
		_ = raw.Close()
		return nil, nil, nil, err
	}
	if err := raw.SetDeadline(time.Time{}); err != nil {
		_ = conn.Close()
		return nil, nil, nil, &ConnError{err}
	}
	return conn, channels, requests, nil
}

// handshakeError names a failed handshake without the text of either side.
func handshakeError(err error) error {
	var connection *ConnError
	var algorithms *ssh.AlgorithmNegotiationError
	switch {
	case errors.As(err, &connection):
		return connection
	case errors.Is(err, ErrHostKey):
		return ErrHostKey
	case errors.As(err, &algorithms):
		return ErrAlgorithms
	}
	var network net.Error
	if errors.As(err, &network) {
		return &ConnError{err: network}
	}
	return &ConnError{errors.New("SSH handshake failed")}
}

// hungUp reports a connection that broke or that the server ended.
func hungUp(err error) bool {
	var network net.Error
	return errors.As(err, &network) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		strings.Contains(err.Error(), "ssh: disconnect")
}

func signIn(cfg Config) ([]ssh.AuthMethod, error) {
	if cfg.PrivateKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(cfg.PrivateKey))
		if err != nil {
			return nil, errors.New("sftp: invalid private key")
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	}
	asked := false
	question := func(_, _ string, questions []string, echos []bool) ([]string, error) {
		if len(questions) == 0 {
			return nil, nil
		}
		if asked || len(questions) != 1 || echos[0] {
			return nil, ErrAuth
		}
		asked = true
		return []string{cfg.Password}, nil
	}
	return []ssh.AuthMethod{ssh.Password(cfg.Password), ssh.KeyboardInteractive(question)}, nil
}

// signInPinned connects and signs in to a server that shows the pinned host key.
func signInPinned(ctx context.Context, cfg Config, dial Dial) (ssh.Conn, <-chan ssh.NewChannel, <-chan *ssh.Request, error) {
	pinned, ok := ParseHostKey(cfg.HostKey)
	if !ok {
		return nil, nil, nil, errors.New("sftp: invalid pinned host key")
	}
	auth, err := signIn(cfg)
	if err != nil {
		return nil, nil, nil, err
	}
	want := pinned.Marshal()
	refused, accepted := false, false
	check := func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if !bytes.Equal(key.Marshal(), want) {
			refused = true
			return ErrHostKey
		}
		accepted = true
		return nil
	}
	conn, channels, requests, err := connect(ctx, cfg.address(), clientConfig(cfg.User, hostKeyAlgorithms(pinned.Type()), check, auth), dial)
	if err == nil {
		return conn, channels, requests, nil
	}
	var algorithms *ssh.AlgorithmNegotiationError
	if refused || errors.As(err, &algorithms) && algorithms.What == "host key" {
		return nil, nil, nil, ErrHostKey
	}
	// Past the host key only the sign-in is left. The library returns the last method's own error, whatever it is.
	if accepted && !hungUp(err) {
		return nil, nil, nil, ErrAuth
	}
	return nil, nil, nil, handshakeError(err)
}

// Fingerprint is a key's SHA-256 fingerprint as ssh-keygen prints it.
func Fingerprint(key ssh.PublicKey) string { return ssh.FingerprintSHA256(key) }

// Format keeps a Config printed by mistake from showing the login (S19-SSH-6).
func (Config) Format(state fmt.State, _ rune) { _, _ = fmt.Fprint(state, "sftp.Config") }
