package grpcx

import (
	"context"
	"math/rand/v2"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	// MaxAttempts is the retry limit from the requirements: at most 3 attempts.
	MaxAttempts = 3
	baseBackoff = 100 * time.Millisecond
)

// roundRobinConfig spreads calls over every address a headless Service
// returns. Without it, gRPC would pin one connection to one Pod.
const roundRobinConfig = `{"loadBalancingConfig":[{"round_robin":{}}]}`

// ClientOptions configures Dial.
type ClientOptions struct {
	// Credentials secures the connection. Nil means mTLS from the directory in
	// TLS_DIR, or plaintext when that is not set (tests and local runs only).
	Credentials credentials.TransportCredentials
	// Idempotent lists full method names ("/pkg.Service/Method") that are safe
	// to retry. Every other method is attempted exactly once.
	Idempotent []string
	// Backoff overrides the first retry delay (tests).
	Backoff time.Duration
}

// Dial creates a client connection with metadata propagation, retries for
// idempotent RPCs, and client-side round robin load balancing.
func Dial(target string, o ClientOptions) (*grpc.ClientConn, error) {
	creds := o.Credentials
	if creds == nil {
		tlsCreds, err := clientTLSCredentials()
		if err != nil {
			return nil, err
		}
		creds = tlsCreds
	}
	if creds == nil {
		creds = insecure.NewCredentials()
	}
	return grpc.NewClient(target, DialOptions(o, grpc.WithTransportCredentials(creds), grpc.WithDefaultServiceConfig(roundRobinConfig))...)
}

// DialOptions returns the interceptor options on their own, for callers that
// create connections differently (bufconn in tests).
func DialOptions(o ClientOptions, extra ...grpc.DialOption) []grpc.DialOption {
	idem := map[string]bool{}
	for _, m := range o.Idempotent {
		idem[m] = true
	}
	backoff := o.Backoff
	if backoff == 0 {
		backoff = baseBackoff
	}
	return append([]grpc.DialOption{
		grpc.WithChainUnaryInterceptor(propagate, retry(idem, backoff)),
		grpc.WithChainStreamInterceptor(propagateStream),
	}, extra...)
}

// outgoing copies the ids from the context into outgoing metadata. A call
// without a request id gets a new one, so every log line of a message can be
// joined across services.
func outgoing(ctx context.Context) context.Context {
	id := RequestID(ctx)
	if id == "" {
		id = NewRequestID()
	}
	pairs := []string{HeaderRequestID, id}
	if uid := UserID(ctx); uid != "" {
		pairs = append(pairs, HeaderUserID, uid)
	}
	return metadata.AppendToOutgoingContext(ctx, pairs...)
}

func propagate(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
	return invoker(outgoing(ctx), method, req, reply, cc, opts...)
}

func propagateStream(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
	return streamer(outgoing(ctx), desc, cc, method, opts...)
}

// retry repeats idempotent calls that failed with UNAVAILABLE.
func retry(idempotent map[string]bool, backoff time.Duration) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if !idempotent[method] {
			return invoker(ctx, method, req, reply, cc, opts...)
		}
		var err error
		for attempt := 1; attempt <= MaxAttempts; attempt++ {
			err = invoker(ctx, method, req, reply, cc, opts...)
			if status.Code(err) != codes.Unavailable || attempt == MaxAttempts {
				return err
			}
			// Exponential backoff with jitter: 1x, 2x, 4x the base delay.
			delay := backoff << (attempt - 1)
			delay += time.Duration(rand.Int64N(int64(delay)/2 + 1))
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return err
			}
		}
		return err
	}
}
