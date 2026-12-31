// Package sftptest runs an SSH server with SFTP in the test process (S19-SSH-7).
package sftptest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
)

// Behavior is what a test changes while the server runs.
type Behavior struct {
	// Password and PublicKey (an authorized_keys line) are what signs in; an empty one is refused. AskPassword takes
	// the password only through a keyboard-interactive question.
	Password, PublicKey string
	AskPassword         bool
	// NoSFTP refuses the subsystem.
	NoSFTP bool
	// FreeBytes and TotalBytes are what statvfs tells; with NoSpaceInfo the server has no such extension.
	FreeBytes, TotalBytes int64
	NoSpaceInfo           bool
	// Full fails every write as a full disk does: OpenSSH sends the general failure.
	Full bool
	// ShortReads answers a read with half of what was asked.
	ShortReads bool
	// LongReads answers a read past the first chunk with more than was asked.
	LongReads bool
	// Silent stops the answers, Garbage sends malformed ones.
	Silent, Garbage bool
	// RefuseAsk refuses the sign-in by a question without asking one, AskCode asks for a code after the password.
	RefuseAsk, AskCode bool
	// NoTypes leaves out what kind of file an entry is.
	NoTypes bool
	// Listing runs before a folder is read.
	Listing func(dir string)
	// ReadOnly refuses writes with "permission denied".
	ReadOnly bool
}

// User signs in to every Server.
const User = "backup-fixture"

// Server is a running SSH server over a folder.
type Server struct {
	Dir      string
	Host     string
	Port     int
	listener net.Listener
	// serveSFTP replaces the package's own SFTP implementation.
	serveSFTP func(dir string, channel io.ReadWriter)
	mu        sync.Mutex
	behavior  Behavior
	signer    ssh.Signer
	algos     ssh.Config
	conns     map[net.Conn]bool
	// Connections counts accepted TCP connections, SignIns the login attempts.
	Connections, SignIns atomic.Int64
}

// New starts a server with its own SFTP implementation over a temporary folder.
func New(t testing.TB, behavior Behavior) *Server { return start(t, behavior, nil) }

func start(t testing.TB, behavior Behavior, serve func(string, io.ReadWriter)) *Server {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0") // #nosec G102 -- Loopback.
	if err != nil {
		t.Fatal(err)
	}
	if behavior.TotalBytes == 0 {
		behavior.FreeBytes, behavior.TotalBytes = 50<<30, 100<<30
	}
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	s := &Server{Dir: t.TempDir(), Host: host, listener: listener, behavior: behavior, serveSFTP: serve, conns: map[net.Conn]bool{}}
	s.Port, _ = strconv.Atoi(port)
	s.NewHostKey(t)
	go s.serve()
	t.Cleanup(func() {
		_ = listener.Close()
		s.Drop()
	})
	return s
}

// Set changes the behavior.
func (s *Server) Set(change func(*Behavior)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.behavior)
}

func (s *Server) now() Behavior {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.behavior
}

// NewHostKey gives the server another host key, as a reinstallation does.
func (s *Server) NewHostKey(t testing.TB) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.signer = signer
}

// OldAlgorithms leaves only SHA-1 key exchanges, as a server from before 2014.
func (s *Server) OldAlgorithms() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.algos = ssh.Config{KeyExchanges: []string{ssh.InsecureKeyExchangeDH14SHA1}}
}

// HostKey is the current host key as an authorized_keys line.
func (s *Server) HostKey() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(bytes.TrimSpace(ssh.MarshalAuthorizedKey(s.signer.PublicKey())))
}

// Address is where the server listens.
func (s *Server) Address() string { return s.listener.Addr().String() }

// Drop cuts every open connection.
func (s *Server) Drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for conn := range s.conns {
		_ = conn.Close()
	}
}

func (s *Server) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.Connections.Add(1)
		s.mu.Lock()
		s.conns[conn] = true
		s.mu.Unlock()
		go func() {
			s.session(conn)
			_ = conn.Close()
			s.mu.Lock()
			delete(s.conns, conn)
			s.mu.Unlock()
		}()
	}
}

func (s *Server) config() *ssh.ServerConfig {
	refused := errors.New("refused")
	password := func(got string) (*ssh.Permissions, error) {
		if want := s.now().Password; want == "" || got != want {
			return nil, refused
		}
		return nil, nil
	}
	config := &ssh.ServerConfig{
		Config:       s.algos,
		MaxAuthTries: 3,
		AuthLogCallback: func(_ ssh.ConnMetadata, method string, _ error) {
			if method != "none" {
				s.SignIns.Add(1)
			}
		},
		PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			want, _, _, _, err := ssh.ParseAuthorizedKey([]byte(s.now().PublicKey))
			if err != nil || meta.User() != User || !bytes.Equal(want.Marshal(), key.Marshal()) {
				return nil, refused
			}
			return nil, nil
		},
	}
	if s.behavior.AskPassword {
		config.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			if s.now().RefuseAsk {
				return nil, refused
			}
			answers, err := ask("", "", []string{"Password: "}, []bool{false})
			if err != nil || len(answers) != 1 {
				return nil, refused
			}
			if s.now().AskCode {
				if _, err := ask("", "", []string{"Code: "}, []bool{false}); err != nil {
					return nil, refused
				}
			}
			return password(answers[0])
		}
	} else {
		config.PasswordCallback = func(meta ssh.ConnMetadata, got []byte) (*ssh.Permissions, error) {
			if meta.User() != User {
				return nil, refused
			}
			return password(string(got))
		}
	}
	config.AddHostKey(s.signer)
	return config
}

func (s *Server) session(raw net.Conn) {
	s.mu.Lock()
	config := s.config()
	s.mu.Unlock()
	conn, channels, requests, err := ssh.NewServerConn(raw, config)
	if err != nil {
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(requests)
	for offered := range channels {
		channel, requests, err := offered.Accept()
		if err != nil {
			return
		}
		go func() {
			for request := range requests {
				ok := request.Type == "subsystem" && !s.now().NoSFTP
				_ = request.Reply(ok, nil)
				if ok {
					go s.sftp(channel)
				}
			}
		}()
	}
}

func (s *Server) sftp(channel ssh.Channel) {
	defer channel.Close()
	if s.serveSFTP != nil {
		s.serveSFTP(s.Dir, channel)
		return
	}
	(&files{server: s, open: map[string]*handle{}}).run(channel)
}
