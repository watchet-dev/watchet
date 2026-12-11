// Package secrets manages the hub's encryption keys and encrypted fields.
package secrets

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/redact"
)

const keyFilename = "encryption.key"

type field struct{ table, column string }

// Keyring provides the active key for new envelopes and old keys for decryption.
type Keyring struct {
	active string
	keys   map[string]cipher.AEAD
	fields []field
	frozen bool
}

func newKeyring() *Keyring {
	return &Keyring{
		keys:   make(map[string]cipher.AEAD),
		fields: []field{{"settings", "key_check"}},
	}
}

// ActiveID returns the ID of the encryption key used for new envelopes.
func (k *Keyring) ActiveID() string { return k.active }

// KIDs lists all available key IDs in sorted order.
func (k *Keyring) KIDs() []string {
	ids := make([]string, 0, len(k.keys))
	for id := range k.keys {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// Format exposes only key IDs, including when Go syntax is requested.
func (k *Keyring) Format(w fmt.State, _ rune) {
	_, _ = fmt.Fprintf(w, "keyring(active=%s, kids=%v)", k.active, k.KIDs())
}

func (k *Keyring) add(keyHex string, active bool) error {
	if active && k.active != "" {
		return errors.New("multiple active keys")
	}
	raw, err := hex.DecodeString(keyHex)
	if err != nil || len(raw) != 32 {
		return errors.New("expected a 64-character hex key")
	}
	idHash := sha256.Sum256(append([]byte("watchet/kid/v1\x00"), raw...))
	id := hex.EncodeToString(idHash[:8])
	if _, exists := k.keys[id]; exists {
		return errors.New("duplicate key")
	}
	dataKey, err := hkdf.Key(sha256.New, raw, nil, "watchet/secrets/v1", 32)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(dataKey)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	k.keys[id] = gcm
	if active {
		k.active = id
	}
	return nil
}

func parse(r io.Reader, register func(...string)) (*Keyring, error) {
	k := newKeyring()
	scanner := bufio.NewScanner(r)
	line := 0
	old := 0
	for scanner.Scan() {
		line++
		input := strings.TrimSpace(scanner.Text())
		if !utf8.ValidString(input) {
			return nil, fmt.Errorf("line %d: expected UTF-8", line)
		}
		if input == "" || strings.HasPrefix(input, "#") {
			continue
		}
		parts := strings.Fields(input)
		if len(parts) != 2 || (parts[0] != "active" && parts[0] != "old") {
			return nil, fmt.Errorf("line %d: expected active or old key", line)
		}
		if parts[0] == "old" {
			old++
			if old > 15 {
				return nil, fmt.Errorf("line %d: at most 15 old keys", line)
			}
		}
		if err := k.add(parts[1], parts[0] == "active"); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if register != nil {
			register(parts[1], strings.ToLower(parts[1]), strings.ToUpper(parts[1]))
		}
	}
	if scanner.Err() != nil {
		return nil, fmt.Errorf("line %d: cannot read keyring", line+1)
	}
	if k.active == "" {
		return nil, fmt.Errorf("line %d: active key required", max(1, line))
	}
	return k, nil
}

// Load reads a keyring from the environment or data directory.
func Load(dir, active, old, keyCheck string, log *slog.Logger) (*Keyring, error) {
	return load(dir, active, old, keyCheck, log, true)
}

// LoadExisting reads a keyring without generating a key file.
func LoadExisting(dir, active, old string, log *slog.Logger) (*Keyring, error) {
	return load(dir, active, old, "", log, false)
}

func load(dir, active, old, keyCheck string, log *slog.Logger, generate bool) (*Keyring, error) {
	path := filepath.Join(dir, keyFilename)
	if active != "" {
		redact.Secret(active, strings.ToLower(active), strings.ToUpper(active))
		k := newKeyring()
		if err := k.add(active, true); err != nil {
			return nil, fmt.Errorf("WATCHET_ENCRYPTION_KEY: %w", err)
		}
		if old != "" {
			parts := strings.Split(old, ",")
			if len(parts) > 15 {
				return nil, errors.New("WATCHET_ENCRYPTION_KEYS_OLD: at most 15 old keys")
			}
			for _, key := range parts {
				redact.Secret(key, strings.ToLower(key), strings.ToUpper(key))
				if err := k.add(key, false); err != nil {
					return nil, fmt.Errorf("WATCHET_ENCRYPTION_KEYS_OLD: %w", err)
				}
			}
		}
		if _, err := os.Lstat(path); err == nil {
			log.Info("encryption.key ignored because the environment key is set")
		}
		return k, nil
	}

	if k, err := loadFile(path); !errors.Is(err, os.ErrNotExist) {
		return k, err
	}
	if !generate {
		return nil, errors.New("encryption key missing")
	}
	if keyCheck != "" {
		return nil, fmt.Errorf("encryption key missing (key id %s)", displayKID(keyCheck))
	}
	created, err := generateFile(dir, path)
	if err != nil {
		return nil, err
	}
	if created {
		log.Warn("generated encryption.key; back it up separately")
	}
	return loadFile(path)
}

func loadFile(path string) (*Keyring, error) {
	permissionErr := fmt.Errorf("encryption key must be a private regular file owned by this user: chmod 600 %s", path)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !validKeyFile(info.Mode(), info.Sys().(*syscall.Stat_t).Uid) {
		return nil, permissionErr
	}
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ELOOP) {
		return nil, permissionErr
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err = file.Stat()
	if err != nil {
		return nil, err
	}
	if !validKeyFile(info.Mode(), info.Sys().(*syscall.Stat_t).Uid) {
		return nil, permissionErr
	}
	return parse(file, redact.Secret)
}

func validKeyFile(mode os.FileMode, uid uint32) bool {
	return mode.IsRegular() && mode.Perm()&0o077 == 0 && int64(uid) == int64(os.Geteuid())
}

func generateFile(dir, path string) (bool, error) {
	directory, err := os.Open(dir)
	if err != nil {
		return false, err
	}
	defer func() { _ = directory.Close() }()
	file, err := os.CreateTemp(dir, ".encryption-key-*")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		_ = file.Close()
		return false, err
	}
	_, err = fmt.Fprintf(file, "# Watchet keyring v1 — keep a copy outside this server\nactive %x\n", raw)
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return false, err
	}
	err = os.Link(file.Name(), path)
	if err != nil && !errors.Is(err, os.ErrExist) {
		return false, err
	}
	return err == nil, errors.Join(os.Remove(file.Name()), directory.Sync())
}
