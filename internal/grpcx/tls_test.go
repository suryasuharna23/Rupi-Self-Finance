package grpcx

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/peer"
)

// testCA signs service certificates the way cert-manager's CA issuer does.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pem  []byte
}

func newCA(t *testing.T, name string) *testCA {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	return &testCA{cert: cert, key: key, pem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

// issue writes tls.crt, tls.key, and ca.crt for a service into dir.
func (ca *testCA) issue(t *testing.T, dir, name string, notAfter time.Time) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		DNSNames:  []string{name, "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter,
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalECPrivateKey(key)
	write := func(file string, b *pem.Block) {
		if err := os.WriteFile(filepath.Join(dir, file), pem.EncodeToMemory(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("tls.crt", &pem.Block{Type: "CERTIFICATE", Bytes: der})
	write("tls.key", &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), ca.pem, 0o600); err != nil {
		t.Fatal(err)
	}
	// Make sure a re-issue has a different modification time even on coarse clocks.
	later := time.Now().Add(time.Duration(len(name)) * time.Second)
	for _, f := range []string{"tls.crt", "tls.key", "ca.crt"} {
		os.Chtimes(filepath.Join(dir, f), later, later)
	}
}

// startTLSServer serves the health service with mTLS and returns its address.
func startTLSServer(t *testing.T, dir string, interval time.Duration) string {
	t.Helper()
	creds, err := serverCredentials(dir, interval)
	if err != nil {
		t.Fatal(err)
	}
	srv, _, err := NewServerE(ServerOptions{Extra: []grpc.ServerOption{grpc.Creds(creds)}})
	if err != nil {
		t.Fatal(err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)
	return lis.Addr().String()
}

func dialTLS(t *testing.T, addr, dir string, interval time.Duration) healthpb.HealthClient {
	t.Helper()
	creds, err := clientCredentials(dir, interval)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(creds),
		grpc.WithAuthority("localhost")) // the certificate names "localhost"
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return healthpb.NewHealthClient(conn)
}

func check(c healthpb.HealthClient) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := c.Check(ctx, &healthpb.HealthCheckRequest{})
	return err
}

func TestMutualTLSAcceptsServicesFromTheSameCA(t *testing.T) {
	ca := newCA(t, "rupi-ca")
	serverDir, clientDir := t.TempDir(), t.TempDir()
	ca.issue(t, serverDir, "user-service", time.Now().Add(time.Hour))
	ca.issue(t, clientDir, "conversation-service", time.Now().Add(time.Hour))

	addr := startTLSServer(t, serverDir, time.Hour)
	if err := check(dialTLS(t, addr, clientDir, time.Hour)); err != nil {
		t.Fatalf("call with a valid certificate: %v", err)
	}
}

// "A Pod without a valid certificate cannot call internal services" (RUPI-210).
func TestMutualTLSRejectsCallersWithoutAValidCertificate(t *testing.T) {
	ca := newCA(t, "rupi-ca")
	serverDir := t.TempDir()
	ca.issue(t, serverDir, "user-service", time.Now().Add(time.Hour))
	addr := startTLSServer(t, serverDir, time.Hour)

	t.Run("plaintext", func(t *testing.T) {
		conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if err := check(healthpb.NewHealthClient(conn)); err == nil {
			t.Error("a plaintext caller was accepted")
		}
	})

	t.Run("TLS without a client certificate", func(t *testing.T) {
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM(ca.pem)
		conn, err := grpc.NewClient("passthrough:///"+addr,
			grpc.WithTransportCredentials(tlsNoClientCert(pool)), grpc.WithAuthority("localhost"))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if err := check(healthpb.NewHealthClient(conn)); err == nil {
			t.Error("a caller without a certificate was accepted")
		}
	})

	t.Run("certificate from another CA", func(t *testing.T) {
		other := newCA(t, "intruder-ca")
		dir := t.TempDir()
		other.issue(t, dir, "intruder", time.Now().Add(time.Hour))
		// The intruder trusts the real CA (it can read it) but its own certificate is not signed by it.
		os.WriteFile(filepath.Join(dir, "ca.crt"), ca.pem, 0o600)
		if err := check(dialTLS(t, addr, dir, time.Hour)); err == nil {
			t.Error("a certificate from another CA was accepted")
		}
	})

	t.Run("expired certificate", func(t *testing.T) {
		dir := t.TempDir()
		ca.issue(t, dir, "old-service", time.Now().Add(-time.Minute))
		if err := check(dialTLS(t, addr, dir, time.Hour)); err == nil {
			t.Error("an expired certificate was accepted")
		}
	})
}

func TestClientRejectsServersItDoesNotTrust(t *testing.T) {
	ca := newCA(t, "rupi-ca")
	intruder := newCA(t, "intruder-ca")
	clientDir := t.TempDir()
	ca.issue(t, clientDir, "conversation-service", time.Now().Add(time.Hour))

	t.Run("server certificate from another CA", func(t *testing.T) {
		serverDir := t.TempDir()
		intruder.issue(t, serverDir, "user-service", time.Now().Add(time.Hour))
		// The server accepts the real client certificate, so only the client's check can stop this.
		os.WriteFile(filepath.Join(serverDir, "ca.crt"), ca.pem, 0o600)
		addr := startTLSServer(t, serverDir, time.Hour)
		if err := check(dialTLS(t, addr, clientDir, time.Hour)); err == nil {
			t.Error("the client trusted a server certificate from another CA")
		}
	})

	t.Run("server certificate for another name", func(t *testing.T) {
		serverDir := t.TempDir()
		ca.issue(t, serverDir, "report-service", time.Now().Add(time.Hour)) // names report-service and localhost
		addr := startTLSServer(t, serverDir, time.Hour)
		creds, err := clientCredentials(clientDir, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(creds),
			grpc.WithAuthority("user-service")) // dialing a different service name
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if err := check(healthpb.NewHealthClient(conn)); err == nil {
			t.Error("the client accepted a certificate that does not name the service it dialed")
		}
	})
}

// "Certificate rotation does not interrupt service" (RUPI-210).
func TestCertificateRotationDoesNotInterruptService(t *testing.T) {
	ca := newCA(t, "rupi-ca")
	serverDir, clientDir := t.TempDir(), t.TempDir()
	ca.issue(t, serverDir, "user-service", time.Now().Add(time.Hour))
	ca.issue(t, clientDir, "conversation-service", time.Now().Add(time.Hour))
	const interval = 10 * time.Millisecond

	addr := startTLSServer(t, serverDir, interval)
	creds, err := clientCredentials(clientDir, interval)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(creds), grpc.WithAuthority("localhost"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c := healthpb.NewHealthClient(conn)
	first, err := serverSerial(c)
	if err != nil {
		t.Fatal(err)
	}

	// cert-manager renews the server certificate: new key, same CA.
	ca.issue(t, serverDir, "user-service", time.Now().Add(2*time.Hour))
	time.Sleep(3 * interval)

	// The established connection keeps working while the files changed under it.
	for range 5 {
		if err := check(c); err != nil {
			t.Fatalf("call after rotation on the existing connection: %v", err)
		}
	}
	// A new connection uses the renewed certificate, without restarting the server.
	conn2, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(creds), grpc.WithAuthority("localhost"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()
	second, err := serverSerial(healthpb.NewHealthClient(conn2))
	if err != nil {
		t.Fatalf("new connection after rotation: %v", err)
	}
	if second == first {
		t.Error("a new connection still got the old server certificate after rotation")
	}

	// The client certificate is renewed the same way.
	ca.issue(t, clientDir, "conversation-service", time.Now().Add(2*time.Hour))
	time.Sleep(3 * interval)
	conn3, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(creds), grpc.WithAuthority("localhost"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn3.Close()
	if err := check(healthpb.NewHealthClient(conn3)); err != nil {
		t.Fatalf("new connection with a renewed client certificate: %v", err)
	}
}

func TestBadFilesAreRejectedAtStartupAndIgnoredOnReload(t *testing.T) {
	if _, err := ServerCredentials(t.TempDir()); err == nil {
		t.Error("an empty TLS directory was accepted")
	}
	ca := newCA(t, "rupi-ca")
	dir := t.TempDir()
	ca.issue(t, dir, "user-service", time.Now().Add(time.Hour))
	src, err := newCertSource(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := src.current()
	// A half-written update must not break the service: keep the last good certificate.
	os.WriteFile(filepath.Join(dir, "tls.crt"), []byte("garbage"), 0o600)
	later := time.Now().Add(time.Minute)
	os.Chtimes(filepath.Join(dir, "tls.crt"), later, later)
	after, _ := src.current()
	if after != before {
		t.Error("a corrupt update replaced the working certificate")
	}
}

func TestDialAndServerUseTLSDirFromEnvironment(t *testing.T) {
	ca := newCA(t, "rupi-ca")
	serverDir, clientDir := t.TempDir(), t.TempDir()
	ca.issue(t, serverDir, "user-service", time.Now().Add(time.Hour))
	ca.issue(t, clientDir, "conversation-service", time.Now().Add(time.Hour))

	t.Setenv(TLSDirEnv, serverDir)
	srv, _ := NewServer(ServerOptions{})
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(lis)
	defer srv.Stop()
	port := lis.Addr().(*net.TCPAddr).Port

	t.Setenv(TLSDirEnv, clientDir)
	dial := func(host string) healthpb.HealthClient {
		conn, err := Dial(net.JoinHostPort(host, strconv.Itoa(port)), ClientOptions{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		return healthpb.NewHealthClient(conn)
	}
	if err := check(dial("localhost")); err != nil {
		t.Errorf("dialing a name the certificate has: %v", err)
	}
	// The certificate names "user-service" and "localhost", not the IP.
	if err := check(dial("127.0.0.1")); err == nil {
		t.Error("dialing a name the certificate does not have was accepted")
	}
}

// helpers for the tests above

func tlsNoClientCert(pool *x509.CertPool) credentials.TransportCredentials {
	return credentials.NewTLS(&tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13})
}

// serverSerial makes one call and returns the serial number of the certificate
// the server presented.
func serverSerial(c healthpb.HealthClient) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var p peer.Peer
	if _, err := c.Check(ctx, &healthpb.HealthCheckRequest{}, grpc.Peer(&p)); err != nil {
		return "", err
	}
	info, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(info.State.PeerCertificates) == 0 {
		return "", errors.New("connection is not TLS")
	}
	return info.State.PeerCertificates[0].SerialNumber.String(), nil
}
