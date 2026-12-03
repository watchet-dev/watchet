package conn

import (
	"crypto/rand"
	"math/big"
	"time"

	"github.com/watchet-dev/watchet/internal/proto"
)

type backoff struct{ delay time.Duration }

func retryReason(status, code int) string {
	switch {
	case status == 401 || code == proto.CloseRevoked:
		return "token rejected"
	case code == proto.CloseDeleted:
		return "server deleted on the hub"
	case code == proto.CloseUnsupported:
		return "protocol not supported by the hub"
	default:
		return ""
	}
}

func (b *backoff) next(duration time.Duration, status, code int, random func(time.Duration) time.Duration) time.Duration {
	if duration >= 5*time.Minute {
		b.delay = 0
	}
	if retryReason(status, code) != "" {
		return 10 * time.Minute
	}
	b.delay = min(max(time.Second, 2*b.delay), 60*time.Second)
	return random(b.delay)
}

func jitter(maximum time.Duration) time.Duration {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(maximum)+1))
	if err != nil {
		return maximum
	}
	return time.Duration(n.Int64())
}
