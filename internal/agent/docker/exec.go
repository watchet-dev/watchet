package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
)

// Exec runs argv through Docker's exec API and streams its three channels.
func (c *Client) Exec(ctx context.Context, container string, argv, env []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	code, err := c.exec(ctx, container, argv, env, stdin, stdout, stderr)
	if err != nil {
		return -1, fmt.Errorf("container %q: %w", container, err)
	}
	return code, nil
}

func (c *Client) exec(ctx context.Context, container string, argv, env []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	create := struct {
		Cmd, Env                                []string
		AttachStdin, AttachStdout, AttachStderr bool
		Tty                                     bool
	}{Cmd: argv, Env: env, AttachStdin: stdin != nil, AttachStdout: true, AttachStderr: true}
	var instance struct {
		ID string `json:"Id"`
	}
	if err := c.execJSON(ctx, http.MethodPost, "/containers/"+url.PathEscape(container)+"/exec", create, &instance); err != nil {
		return -1, err
	}
	if instance.ID == "" {
		return -1, fmt.Errorf("missing Docker exec id")
	}
	path := "/exec/" + url.PathEscape(instance.ID)
	if err := c.execStream(ctx, path, stdin, stdout, stderr); err != nil {
		return -1, err
	}
	var status struct{ ExitCode *int }
	if err := c.execJSON(ctx, http.MethodGet, path+"/json", nil, &status); err != nil {
		return -1, err
	}
	if status.ExitCode == nil {
		return -1, fmt.Errorf("missing Docker exec exit code")
	}
	return *status.ExitCode, nil
}

func (c *Client) execJSON(ctx context.Context, method, path string, body, result any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.transport.RoundTrip(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("docker %s returned HTTP %d", method, response.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(response.Body, maxResponse)).Decode(result)
}

func (c *Client) execStream(ctx context.Context, path string, stdin io.Reader, stdout, stderr io.Writer) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://docker"+path+"/start", bytes.NewBufferString(`{"Detach":false,"Tty":false}`))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "tcp")
	conn, err := c.transport.DialContext(ctx, "unix", "docker")
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if err := request.Write(conn); err != nil {
		return err
	}
	stream := bufio.NewReader(conn)
	response, err := http.ReadResponse(stream, request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusSwitchingProtocols {
		return fmt.Errorf("docker exec start returned HTTP %d", response.StatusCode)
	}
	input := make(chan error, 1)
	if stdin != nil {
		go streamExecInput(conn, stdin, input)
	}
	err = readExecFrames(stream, stdout, stderr)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	select {
	case inputErr := <-input:
		if inputErr != nil {
			return inputErr
		}
	default:
	}
	return err
}

func streamExecInput(conn net.Conn, stdin io.Reader, result chan<- error) {
	_, err := io.Copy(conn, stdin)
	if err == nil {
		err = conn.(*net.UnixConn).CloseWrite()
	}
	result <- err
	if err != nil {
		_ = conn.Close()
	}
}

func readExecFrames(stream io.Reader, stdout, stderr io.Writer) error {
	const maxFrame = 1 << 20
	var header [8]byte
	for {
		if _, err := io.ReadFull(stream, header[:]); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		length := binary.BigEndian.Uint32(header[4:])
		if length > maxFrame {
			return fmt.Errorf("docker exec frame exceeds %d bytes", maxFrame)
		}
		var output io.Writer
		switch header[0] {
		case 1:
			output = stdout
		case 2, 3:
			output = stderr
		default:
			return fmt.Errorf("unexpected Docker exec stream %d", header[0])
		}
		if output == nil {
			output = io.Discard
		}
		if _, err := io.CopyN(output, stream, int64(length)); err != nil {
			return err
		}
	}
}
