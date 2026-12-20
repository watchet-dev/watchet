package selfbackup

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

const manifestLimit int64 = 64 << 10

// databaseLimit caps watchet.db in an archive: restore refuses more, so create refuses it too.
var databaseLimit int64 = 10 << 30

// Manifest is the versioned archive metadata, containing public key IDs only.
type Manifest struct {
	Format        int      `json:"format"`
	Version       string   `json:"version"`
	Commit        string   `json:"commit"`
	CreatedMS     int64    `json:"created_ms"`
	LastMigration int64    `json:"last_migration"`
	SQLiteVersion string   `json:"sqlite_version"`
	KeyID         string   `json:"key_id"`
	KeyIDs        []string `json:"key_ids"`
	DBSize        int64    `json:"db_size"`
	DBSHA256      string   `json:"db_sha256"`
}

func extract(ctx context.Context, source io.Reader, out io.Writer) (Manifest, error) {
	var manifest Manifest
	compressed := bufio.NewReader(contextReader{ctx, source})
	z, err := gzip.NewReader(compressed)
	if err != nil {
		return manifest, errors.New("invalid backup gzip")
	}
	defer func() { _ = z.Close() }()
	z.Multistream(false)
	tr := tar.NewReader(io.LimitReader(z, databaseLimit+manifestLimit+(2<<20)))
	if _, err := archiveEntry(tr, "manifest.json", manifestLimit); err != nil {
		return manifest, err
	}
	raw, err := io.ReadAll(io.LimitReader(tr, manifestLimit+1))
	if err != nil || int64(len(raw)) > manifestLimit || json.Unmarshal(raw, &manifest) != nil || manifest.Format != 1 {
		return manifest, errors.New("invalid backup manifest")
	}
	header, err := archiveEntry(tr, "watchet.db", databaseLimit)
	if err != nil {
		return manifest, err
	}
	if header.Size != manifest.DBSize {
		return manifest, errors.New("backup database size does not match manifest")
	}
	hash := sha256.New()
	n, err := copyContext(ctx, io.MultiWriter(out, hash), io.LimitReader(tr, databaseLimit+1))
	if err != nil {
		return manifest, err
	}
	if n != header.Size || hex.EncodeToString(hash.Sum(nil)) != manifest.DBSHA256 {
		return manifest, errors.New("backup database checksum does not match manifest")
	}
	if _, err := tr.Next(); !errors.Is(err, io.EOF) {
		return manifest, errors.New("unexpected backup tar entry")
	}
	if n, err := io.CopyN(io.Discard, z, 1); n != 0 || !errors.Is(err, io.EOF) {
		return manifest, errors.New("unexpected data after backup tar")
	}
	if _, err := compressed.ReadByte(); !errors.Is(err, io.EOF) {
		return manifest, errors.New("unexpected data after backup gzip")
	}
	return manifest, nil
}

func archiveEntry(r *tar.Reader, name string, limit int64) (*tar.Header, error) {
	h, err := r.Next()
	if err != nil || h.Name != name || h.Typeflag != tar.TypeReg || h.Size < 0 || h.Size > limit {
		return nil, fmt.Errorf("invalid backup entry %s", name)
	}
	return h, nil
}

type contextReader struct {
	ctx    context.Context
	source io.Reader
}

func (r contextReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(b)
}

func copyContext(ctx context.Context, to io.Writer, from io.Reader) (int64, error) {
	return io.Copy(to, contextReader{ctx, from})
}

func writeArchive(ctx context.Context, file *os.File, path string, manifest Manifest) (err error) {
	snapshot, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, snapshot.Close()) }()
	data, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	z := gzip.NewWriter(file)
	tr := tar.NewWriter(z)
	defer func() { err = errors.Join(err, tr.Close(), z.Close()) }()
	if err := tr.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(data))}); err != nil {
		return err
	}
	if _, err := tr.Write(data); err != nil {
		return err
	}
	if err := tr.WriteHeader(&tar.Header{Name: "watchet.db", Mode: 0o600, Size: manifest.DBSize}); err != nil {
		return err
	}
	_, err = copyContext(ctx, tr, snapshot)
	return err
}
