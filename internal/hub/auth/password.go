package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"math"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

type parameters struct {
	memory, passes uint32
	threads        uint8
}

var currentParameters = parameters{memory: 19456, passes: 2, threads: 1}

// lightParameters are the smallest Argon2id cost, for in-process tests that sign in many times (NewLightHashing).
var lightParameters = parameters{memory: 8, passes: 1, threads: 1}

type hashEngine func(context.Context, string, []byte, parameters) ([]byte, error)

type passwords struct {
	clock  clock.Clock
	slots  chan struct{}
	engine hashEngine
	params parameters
}

func newPasswords(c clock.Clock, engine hashEngine) *passwords {
	if engine == nil {
		engine = func(_ context.Context, password string, salt []byte, p parameters) ([]byte, error) {
			key := argon2.IDKey([]byte(password), salt, p.passes, p.memory, p.threads, 32)
			// The work area is p.memory KiB of garbage now; an idle hub may not collect it for minutes (S0-1).
			debug.FreeOSMemory()
			return key, nil
		}
	}
	return &passwords{clock: c, slots: make(chan struct{}, 2), engine: engine, params: currentParameters}
}

// newLightPasswords hashes at lightParameters and leaves the work area to the collector: only the production cost
// needs it returned. A hash made at other parameters still verifies at its own cost.
func newLightPasswords(c clock.Clock) *passwords {
	p := newPasswords(c, func(_ context.Context, password string, salt []byte, params parameters) ([]byte, error) {
		return argon2.IDKey([]byte(password), salt, params.passes, params.memory, params.threads, 32), nil
	})
	p.params = lightParameters
	return p
}

func (p *passwords) derive(ctx context.Context, password string, salt []byte, params parameters) ([]byte, error) {
	select {
	case p.slots <- struct{}{}:
	default:
		timer := p.clock.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C():
			return nil, db.ErrBusy
		case p.slots <- struct{}{}:
		}
	}
	defer func() { <-p.slots }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// A completed hash is returned even if ctx ended meanwhile: the caller charges an attempt whose work was done.
	return p.engine(ctx, password, salt, params)
}

func (p *passwords) Hash(ctx context.Context, password string) (string, error) {
	return p.encode(ctx, password, p.params)
}

func (p *passwords) encode(ctx context.Context, password string, params parameters) (string, error) {
	var salt [16]byte
	rand.Read(salt[:])
	key, err := p.derive(ctx, password, salt[:], params)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", params.memory, params.passes, params.threads,
		base64.RawStdEncoding.EncodeToString(salt[:]), base64.RawStdEncoding.EncodeToString(key)), nil
}

func (p *passwords) Verify(ctx context.Context, password, encoded string) (valid, upgrade bool, err error) {
	params, salt, expected, ok := parsePHC(encoded)
	if !ok {
		return false, false, nil
	}
	key, err := p.derive(ctx, password, salt, params)
	if err != nil {
		return false, false, err
	}
	valid = subtle.ConstantTimeCompare(key, expected) == 1
	return valid, valid && params != p.params, nil
}

func parsePHC(encoded string) (parameters, []byte, []byte, bool) {
	var p parameters
	parts := strings.SplitN(encoded, "$", 7)
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v=19" {
		return p, nil, nil, false
	}
	costs := strings.SplitN(parts[3], ",", 4)
	if len(costs) != 3 {
		return p, nil, nil, false
	}
	memory, mOK := phcCost(costs[0], "m=", 32)
	passes, tOK := phcCost(costs[1], "t=", 32)
	threads, pOK := phcCost(costs[2], "p=", 8)
	if !mOK || !tOK || !pOK || memory < 8*threads ||
		memory > math.MaxUint32 || passes > math.MaxUint32 || threads > math.MaxUint8 {
		return p, nil, nil, false
	}
	salt, saltErr := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	key, keyErr := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	p = parameters{memory: uint32(memory), passes: uint32(passes), threads: uint8(threads)}
	return p, salt, key, saltErr == nil && keyErr == nil && len(salt) == 16 && len(key) == 32
}

func phcCost(s, prefix string, bits int) (uint64, bool) {
	value, ok := strings.CutPrefix(s, prefix)
	n, err := strconv.ParseUint(value, 10, bits)
	return n, ok && err == nil && n > 0
}
