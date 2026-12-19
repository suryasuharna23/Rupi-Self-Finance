package grpcx

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// TLSDirEnv names the environment variable holding the directory with the
// service certificate: tls.crt, tls.key, and ca.crt (a cert-manager Secret
// mounted as files). When it is empty, services run without TLS (local runs and
// unit tests only).
const TLSDirEnv = "TLS_DIR"

// reloadInterval is how often the certificate files are checked for changes.
const reloadInterval = 5 * time.Second

// certSource serves the current certificate and CA pool from files and
// reloads them when the files change. A renewed certificate takes effect on the
// next handshake; established connections are not touched.
type certSource struct {
	dir      string
	interval time.Duration
	now      func() time.Time

	mu      sync.Mutex
	checked time.Time
	stamp   string // modification times of the three files
	cert    *tls.Certificate
	pool    *x509.CertPool
	loadErr error
}

func newCertSource(dir string, interval time.Duration) (*certSource, error) {
	s := &certSource{dir: dir, interval: interval, now: time.Now}
	if err := s.reload(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *certSource) files() []string {
	return []string{filepath.Join(s.dir, "tls.crt"), filepath.Join(s.dir, "tls.key"), filepath.Join(s.dir, "ca.crt")}
}

func (s *certSource) currentStamp() (string, error) {
	var stamp string
	for _, f := range s.files() {
		info, err := os.Stat(f) // follows the symlinks Kubernetes uses for atomic updates
		if err != nil {
			return "", err
		}
		stamp += info.ModTime().UTC().Format(time.RFC3339Nano) + ";"
	}
	return stamp, nil
}

func (s *certSource) reload() error {
	stamp, err := s.currentStamp()
	if err != nil {
		return fmt.Errorf("read TLS files in %s: %w", s.dir, err)
	}
	pair, err := tls.LoadX509KeyPair(filepath.Join(s.dir, "tls.crt"), filepath.Join(s.dir, "tls.key"))
	if err != nil {
		return fmt.Errorf("load service certificate: %w", err)
	}
	caPEM, err := os.ReadFile(filepath.Join(s.dir, "ca.crt"))
	if err != nil {
		return fmt.Errorf("read CA certificate: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return errors.New("ca.crt contains no certificate")
	}
	s.mu.Lock()
	s.cert, s.pool, s.stamp, s.checked, s.loadErr = &pair, pool, stamp, s.now(), nil
	s.mu.Unlock()
	return nil
}

// current returns the certificate and CA pool, reloading first when the files
// changed. If a reload fails (for example a half-written update), the last
// good values stay in use.
func (s *certSource) current() (*tls.Certificate, *x509.CertPool) {
	s.mu.Lock()
	due := s.now().Sub(s.checked) >= s.interval
	if due {
		s.checked = s.now()
	}
	stamp := s.stamp
	s.mu.Unlock()
	if due {
		if now, err := s.currentStamp(); err == nil && now != stamp {
			if err := s.reload(); err != nil {
				s.mu.Lock()
				s.loadErr = err
				s.mu.Unlock()
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cert, s.pool
}

// ServerCredentials returns credentials that require every client to present a
// certificate signed by the CA in dir.
func ServerCredentials(dir string) (credentials.TransportCredentials, error) {
	return serverCredentials(dir, reloadInterval)
}

func serverCredentials(dir string, interval time.Duration) (credentials.TransportCredentials, error) {
	src, err := newCertSource(dir, interval)
	if err != nil {
		return nil, err
	}
	return credentials.NewTLS(&tls.Config{
		MinVersion: tls.VersionTLS13,
		ClientAuth: tls.RequireAndVerifyClientCert,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			cert, _ := src.current()
			return cert, nil
		},
		// Choose the client CA pool per handshake, so a rotated CA applies without a restart.
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			cert, pool := src.current()
			return &tls.Config{
				MinVersion:   tls.VersionTLS13,
				ClientAuth:   tls.RequireAndVerifyClientCert,
				ClientCAs:    pool,
				Certificates: []tls.Certificate{*cert},
			}, nil
		},
	}), nil
}

// ClientCredentials returns credentials that present this service's
// certificate and verify the server's certificate against the CA in dir and the
// name that was dialed.
func ClientCredentials(dir string) (credentials.TransportCredentials, error) {
	return clientCredentials(dir, reloadInterval)
}

func clientCredentials(dir string, interval time.Duration) (credentials.TransportCredentials, error) {
	src, err := newCertSource(dir, interval)
	if err != nil {
		return nil, err
	}
	return credentials.NewTLS(&tls.Config{
		MinVersion: tls.VersionTLS13,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			cert, _ := src.current()
			return cert, nil
		},
		// The standard verification uses a fixed root pool. Verify by hand
		// against the current pool instead, so a rotated CA applies without a restart.
		InsecureSkipVerify: true, //nolint:gosec // replaced by VerifyConnection below
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("server presented no certificate")
			}
			// An empty name (a dial by IP address) would make Verify skip the
			// hostname check, so any certificate from the CA would be accepted.
			if cs.ServerName == "" {
				return errors.New("dial a service name, not an IP address: the server certificate cannot be checked without one")
			}
			_, pool := src.current()
			inter := x509.NewCertPool()
			for _, c := range cs.PeerCertificates[1:] {
				inter.AddCert(c)
			}
			_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{
				Roots: pool, Intermediates: inter, DNSName: cs.ServerName,
				KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			})
			return err
		},
	}), nil
}

// tlsDirFromEnv returns TLS_DIR, or "" when TLS is off.
func tlsDirFromEnv() string { return os.Getenv(TLSDirEnv) }

// serverTLSOptions returns the gRPC server option for mTLS when TLS_DIR is set.
func serverTLSOptions() ([]grpc.ServerOption, error) {
	dir := tlsDirFromEnv()
	if dir == "" {
		return nil, nil
	}
	creds, err := ServerCredentials(dir)
	if err != nil {
		return nil, err
	}
	return []grpc.ServerOption{grpc.Creds(creds)}, nil
}

// clientTLSCredentials returns mTLS client credentials when TLS_DIR is set, or nil.
func clientTLSCredentials() (credentials.TransportCredentials, error) {
	dir := tlsDirFromEnv()
	if dir == "" {
		return nil, nil
	}
	return ClientCredentials(dir)
}
