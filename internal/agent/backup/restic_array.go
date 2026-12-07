package backup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
)

var errResticJSON = errors.New("invalid or oversized restic JSON")

// Limit each token or snapshot independently while allowing arbitrarily long arrays.
// The decoder can also hold the bounded read-ahead from its preceding operation.
type resticJSON struct {
	decoder *json.Decoder
	input   io.LimitedReader
}

func (d *resticJSON) token() (json.Token, error) {
	d.input.N = maxResticLine + 1
	start := d.decoder.InputOffset()
	token, err := d.decoder.Token()
	if d.decoder.InputOffset()-start > maxResticLine {
		return nil, errResticJSON
	}
	return token, err
}

func (d *resticJSON) more() bool {
	d.input.N = maxResticLine + 1
	return d.decoder.More()
}

func (d *resticJSON) expect(delimiter json.Delim) error {
	token, err := d.token()
	if err != nil || token != delimiter {
		return errResticJSON
	}
	return nil
}

func (d *resticJSON) array(item func(*resticJSON) error) error {
	open, err := d.token()
	if err == nil && open == nil {
		return nil
	}
	if err != nil || open != json.Delim('[') {
		return errResticJSON
	}
	for d.more() {
		if err := item(d); err != nil {
			return err
		}
	}
	return d.expect(']')
}

func (d *resticJSON) snapshot() (resticSnapshot, error) {
	d.input.N = maxResticLine + 1
	start := d.decoder.InputOffset()
	var snapshot resticSnapshot
	err := d.decoder.Decode(&snapshot)
	if err != nil || d.decoder.InputOffset()-start > maxResticLine || !snapshotID.MatchString(snapshot.ID) {
		return resticSnapshot{}, errResticJSON
	}
	return snapshot, nil
}

func (d *resticJSON) skipValue() error {
	depth := 0
	for {
		token, err := d.token()
		if err != nil {
			return err
		}
		switch token {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth <= 0 {
			return nil
		}
		if depth > 64 {
			return errResticJSON
		}
	}
}

func (d *resticJSON) forgottenGroup(removed map[string]int) error {
	if err := d.expect('{'); err != nil {
		return err
	}
	for d.more() {
		field, err := d.token()
		if err != nil {
			return err
		}
		if field == "remove" {
			err = d.array(func(d *resticJSON) error {
				snapshot, err := d.snapshot()
				if err == nil {
					removed[snapshot.ID]++
				}
				return err
			})
		} else {
			err = d.skipValue()
		}
		if err != nil {
			return err
		}
	}
	return d.expect('}')
}

func (e *Engine) resticArray(ctx context.Context, env []string, log *secretTail, item func(*resticJSON) error, args ...string) (*resticOutput, error) {
	reader, writer := io.Pipe()
	finished := make(chan error, 1)
	go func() {
		defer reader.Close()
		stream := &resticJSON{input: io.LimitedReader{R: reader}}
		stream.decoder = json.NewDecoder(&stream.input)
		err := stream.array(item)
		if err == nil {
			if _, end := stream.token(); !errors.Is(end, io.EOF) || stream.input.N == 0 {
				err = errResticJSON
			}
		}
		if err != nil {
			// Retain the process exit code and stderr even if stdout cannot be parsed.
			_, _ = io.Copy(io.Discard, reader)
		}
		finished <- err
	}()
	result := e.runRestic(ctx, env, log, writer, nil, args...)
	_ = writer.Close()
	return result, <-finished
}
