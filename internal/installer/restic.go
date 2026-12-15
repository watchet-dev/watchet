package installer

// ResticVersion is the pinned release used by the installer and backup tests.
const ResticVersion = "0.20.0"

// ResticSHA256 contains the release archive hashes for supported Linux architectures.
var ResticSHA256 = map[string]string{
	"amd64": "0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7",
	"arm":   "34fcedbb2493ade701e166af0cef5ea3d3f5aad1b0c268c7105e1ec511b7d7e1",
	"arm64": "1188daded239bccb5952a01d2ad33e77a0d3dc34f9d9fc1e7fdda618d44938ef",
}
