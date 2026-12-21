package s3

import (
	"crypto/md5" //nolint:gosec // S3 requires Content-MD5 on writes; it is a transfer checksum, not a security measure.
	"hash"
)

// NewMD5 returns the digest Content-MD5 needs; every MD5 of the hub goes through here.
func NewMD5() hash.Hash { return md5.New() } //nolint:gosec // see the import
