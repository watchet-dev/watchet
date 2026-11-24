package selfbackup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestS0_BAK_7_archiveRejections(t *testing.T) {
	cases := []struct {
		name     string
		header   tar.Header
		manifest string
	}{
		{"path", tar.Header{Name: "../watchet.db", Typeflag: tar.TypeReg, Mode: 0o600}, `{"format":1,"db_size":0}`},
		{"symlink", tar.Header{Name: "watchet.db", Typeflag: tar.TypeSymlink, Linkname: "other"}, `{"format":1,"db_size":0}`},
		{"wrong format", tar.Header{Name: "watchet.db", Typeflag: tar.TypeReg, Mode: 0o600}, `{"format":2,"db_size":0}`},
		{"sha mismatch", tar.Header{Name: "watchet.db", Typeflag: tar.TypeReg, Mode: 0o600}, `{"format":1,"db_size":0,"db_sha256":"incorrect"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var data bytes.Buffer
			z := gzip.NewWriter(&data)
			tw := tar.NewWriter(z)
			if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(tc.manifest))}); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(tw, tc.manifest); err != nil {
				t.Fatal(err)
			}
			if err := tw.WriteHeader(&tc.header); err != nil {
				t.Fatal(err)
			}
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := extract(t.Context(), bytes.NewReader(data.Bytes()), io.Discard); err == nil {
				t.Fatal("accepted invalid archive")
			}
		})
	}
}

func FuzzRestoreArchive(f *testing.F) {
	f.Add([]byte("invalid gzip"))
	f.Add([]byte{})
	var data bytes.Buffer
	z := gzip.NewWriter(&data)
	tw := tar.NewWriter(z)
	meta, _ := json.Marshal(Manifest{Format: 1})
	_ = tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(meta))})
	_, _ = tw.Write(meta)
	_ = tw.Close()
	_ = z.Close()
	f.Add(data.Bytes())
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = extract(t.Context(), bytes.NewReader(data), io.Discard)
	})
}

func TestS0_BAK_7_archiveBoundsAndExtraEntry(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		manifestSize, dbSize int64
		extra                bool
		want                 string
	}{
		{"oversize manifest", manifestLimit + 1, 0, false, "invalid backup entry manifest.json"},
		{"oversize database", 0, databaseLimit + 1, false, "invalid backup entry watchet.db"},
		{"extra entry", 0, 0, true, "unexpected backup tar entry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var data bytes.Buffer
			z := gzip.NewWriter(&data)
			tw := tar.NewWriter(z)
			metadata, err := json.Marshal(Manifest{Format: 1, DBSize: tc.dbSize, DBSHA256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"})
			if err != nil {
				t.Fatal(err)
			}
			if tc.manifestSize == 0 {
				tc.manifestSize = int64(len(metadata))
			}
			oversizedManifest := tc.manifestSize > manifestLimit
			if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: tc.manifestSize}); err != nil {
				t.Fatal(err)
			}
			if !oversizedManifest {
				if _, err := tw.Write(metadata); err != nil {
					t.Fatal(err)
				}
				if err := tw.WriteHeader(&tar.Header{Name: "watchet.db", Mode: 0o600, Size: tc.dbSize}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.extra {
				if err := tw.WriteHeader(&tar.Header{Name: "extra", Mode: 0o600}); err != nil {
					t.Fatal(err)
				}
				if err := tw.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			_, err = extract(t.Context(), bytes.NewReader(data.Bytes()), &out)
			if err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() > 0 {
				t.Fatalf("rejection = %v, output = %d bytes", err, out.Len())
			}
		})
	}
}
