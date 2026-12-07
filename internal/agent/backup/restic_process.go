package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/redact"
)

const (
	maxResticLine = 64 << 10
	logTailSize   = 4 << 10
)

type lines struct {
	data    []byte
	discard bool
	consume func([]byte)
}

func (l *lines) Write(data []byte) (int, error) {
	size := len(data)
	for len(data) > 0 {
		line, rest, ended := bytes.Cut(data, []byte{'\n'})
		if len(l.data)+len(line) > maxResticLine {
			l.discard = true
		}
		if !l.discard {
			l.data = append(l.data, line...)
		}
		if ended {
			l.flush()
		}
		data = rest
	}
	return size, nil
}

func (l *lines) flush() {
	if !l.discard && len(l.data) != 0 {
		l.consume(l.data)
	}
	l.discard, l.data = false, l.data[:0]
}

type secretTail struct {
	secrets   [][]byte
	lookahead int
	pending   []byte
	tail      []byte
}

func newSecretTail(secrets ...string) *secretTail {
	t := &secretTail{tail: make([]byte, 0, logTailSize)}
	for _, secret := range secrets {
		if len(secret) >= 8 {
			t.secrets = append(t.secrets, []byte(secret))
			t.lookahead = max(t.lookahead, len(secret)-1)
		}
	}
	return t
}

func (t *secretTail) Write(data []byte) (int, error) {
	t.pending = append(t.pending, data...)
	t.mask(t.lookahead)
	return len(data), nil
}

func (t *secretTail) mask(lookahead int) {
	data := t.pending
	for len(data) > lookahead {
		first, width := len(data), 0
		for _, secret := range t.secrets {
			if at := bytes.Index(data, secret); at >= 0 && (at < first || at == first && len(secret) > width) {
				first, width = at, len(secret)
			}
		}
		if first >= len(data)-lookahead {
			end := len(data) - lookahead
			t.append(data[:end])
			data = data[end:]
			break
		}
		t.append(data[:first])
		t.append([]byte("[redacted]"))
		data = data[first+width:]
	}
	t.pending = append(t.pending[:0], data...)
}

func (t *secretTail) append(data []byte) {
	if len(data) >= logTailSize {
		t.tail = append(t.tail[:0], data[len(data)-logTailSize:]...)
		return
	}
	if overflow := len(t.tail) + len(data) - logTailSize; overflow > 0 {
		t.tail = append(t.tail[:0], t.tail[overflow:]...)
	}
	t.tail = append(t.tail, data...)
}

func (t *secretTail) String() string {
	t.mask(0)
	return cutString(redact.String(string(t.tail)), logTailSize)
}

// MaskOutput applies the backup log masker to local setup diagnostics.
func MaskOutput(message string, secrets ...string) string {
	log := newSecretTail(secrets...)
	_, _ = log.Write([]byte(message))
	return log.String()
}

type resticMessages struct {
	storageRefused bool
	deleteRefused  bool
	framing        string
	dumpExit       string
}

var (
	storage507  = regexp.MustCompile(`(?i)(?:HTTP[^0-9\n]*507\b|\b507 Insufficient Storage)`)
	delete403   = regexp.MustCompile(`^Remove\(<(?:data|index)/[a-f0-9]+>\) failed: unexpected HTTP response \(403\): 403 Forbidden\b`)
	badFraming  = regexp.MustCompile(`framing check failed: missing (?:head|trailer)`)
	dumpFailure = regexp.MustCompile(`dump tool exited with code -?[0-9]+`)
)

func (e *resticMessages) line(line []byte) {
	e.storageRefused = e.storageRefused || storage507.Match(line)
	e.deleteRefused = e.deleteRefused || delete403.Match(line)
	if match := badFraming.Find(line); len(match) != 0 {
		e.framing = string(match)
	}
	if match := dumpFailure.Find(line); len(match) != 0 {
		e.dumpExit = string(match)
	}
}

func (e resticMessages) failure(code int) string {
	switch {
	case code == 12:
		return "wrong repository password"
	case code == 10:
		return "repository not initialized"
	case e.storageRefused:
		return "storage refused by hub"
	case e.framing != "":
		return e.framing
	case e.dumpExit != "":
		return e.dumpExit
	default:
		return "restic exited with code " + strconv.Itoa(code)
	}
}

type resticOutput struct {
	result      []byte
	summary     backupSummary
	stdout      lines
	stderr      lines
	stdoutErr   resticMessages
	stderrErr   resticMessages
	code        int
	failure     string
	prunedBytes int64
}

type backupSummary struct {
	MessageType string    `json:"message_type"`
	SnapshotID  string    `json:"snapshot_id"`
	BytesDone   *int64    `json:"bytes_done"`
	DumpBytes   int64     `json:"total_bytes_processed"`
	AddedBytes  int64     `json:"data_added"`
	BackupStart time.Time `json:"backup_start"`
	RemovedSize int64     `json:"size_removed"`
}

func (e *Engine) restic(ctx context.Context, env []string, log *secretTail, onBytes func(int64), args ...string) *resticOutput {
	return e.runRestic(ctx, env, log, nil, onBytes, args...)
}

func (e *Engine) runRestic(ctx context.Context, env []string, log *secretTail, stdout io.Writer, onBytes func(int64), args ...string) *resticOutput {
	result := &resticOutput{code: -1}
	result.stdout.consume = func(line []byte) {
		var event backupSummary
		if json.Unmarshal(line, &event) == nil {
			if event.RemovedSize > 0 {
				result.prunedBytes = event.RemovedSize
			}
			if event.MessageType == "summary" {
				result.summary = event
			}
			if event.BytesDone != nil && onBytes != nil {
				onBytes(*event.BytesDone)
			}
			if event.MessageType == "" {
				result.result = append(result.result[:0], line...)
			}
		}
		result.stdoutErr.line(line)
	}
	if stdout == nil {
		stdout = &result.stdout
	}
	result.stderr.consume = result.stderrErr.line
	stderr := streamLog{lines: &result.stderr, log: log}
	if ctx.Err() != nil {
		result.failure = "timeout"
		return result
	}
	child, err := startProcess(LocalCommand{
		Argv: e.resticArgs(args...), Search: e.options.Search, Env: env, Stdout: stdout, Stderr: stderr,
	}, true)
	if err != nil {
		result.failure = "cannot start restic"
		return result
	}
	type exitResult struct {
		code int
		err  error
	}
	finished := make(chan exitResult, 1)
	go func() {
		code, err := child.wait()
		finished <- exitResult{code, err}
	}()
	var exit exitResult
	select {
	case exit = <-finished:
	case <-ctx.Done():
		grace := e.options.Clock.NewTimer(30 * time.Second)
		defer grace.Stop()
		_ = child.signal(syscall.SIGINT)
		select {
		case exit = <-finished:
		case <-grace.C():
			_ = child.signal(syscall.SIGKILL)
			exit = <-finished
		}
	}
	result.stdout.flush()
	result.stderr.flush()
	result.code = exit.code
	switch {
	case ctx.Err() != nil:
		result.failure = "timeout"
	case exit.code != 0:
		messages := result.stderrErr
		messages.storageRefused = messages.storageRefused || result.stdoutErr.storageRefused
		if messages.framing == "" {
			messages.framing = result.stdoutErr.framing
		}
		if messages.dumpExit == "" {
			messages.dumpExit = result.stdoutErr.dumpExit
		}
		result.failure = messages.failure(exit.code)
	case exit.err != nil:
		result.failure = "cannot read restic output"
	}
	return result
}

type streamLog struct {
	lines *lines
	log   *secretTail
}

func (s streamLog) Write(data []byte) (int, error) {
	_, _ = s.lines.Write(data)
	return s.log.Write(data)
}

func (e *Engine) deadline(ctx context.Context) (context.Context, context.CancelFunc) {
	if deadline, ok := ctx.Deadline(); ok {
		return clock.WithTimeout(ctx, e.options.Clock, deadline.Sub(e.options.Clock.Now())-35*time.Second)
	}
	return context.WithCancel(ctx)
}

func (e *Engine) progress(ctx context.Context, emit func(any), current func() any) func() {
	emit(current())
	ticker := e.options.Clock.NewTicker(time.Minute)
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C():
				emit(current())
			}
		}
	}()
	return func() { close(done); <-stopped }
}

func logStep(secrets *secretTail, step, issue string) {
	_, _ = fmt.Fprintf(secrets, "%s: %s\n", step, strings.TrimSpace(issue))
}
