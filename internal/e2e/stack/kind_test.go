//go:build kind

package stack

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	transactionv1 "github.com/suryasuharna23/rupi/gen/rupi/transaction/v1"
	"github.com/suryasuharna23/rupi/internal/fakes"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/storage"
	"github.com/suryasuharna23/rupi/internal/transaction"
)

// kindEnv is the Helm chart deployed on kind with fakes.enabled=true
// (USE_FAKES=1 scripts/kind-deploy.sh rupi-dev). The test process reaches the
// cluster through kubectl port-forward and uses the same PostgreSQL the
// services use, so it checks what was really stored.
//
//	go test -tags kind -count=1 -v ./internal/e2e/stack
//
// RUPI_E2E_NAMESPACE selects the namespace (default rupi-dev).
type kindEnv struct {
	secret      string
	adapterURL  string
	telegramURL string
	llmURL      string
	db          *pgxpool.Pool
	txs         *transaction.Client
}

func (e *kindEnv) Webhook() string                   { return e.adapterURL + "/telegram/webhook" }
func (e *kindEnv) Secret() string                    { return e.secret }
func (e *kindEnv) DB() *pgxpool.Pool                 { return e.db }
func (e *kindEnv) Transactions() *transaction.Client { return e.txs }

func (e *kindEnv) Sent(t *testing.T, chatID int64) []fakes.SentMessage {
	t.Helper()
	var out []fakes.SentMessage
	getJSON(t, fmt.Sprintf("%s/_sent?chat_id=%d", e.telegramURL, chatID), &out)
	return out
}

func (e *kindEnv) LLMCalls(t *testing.T) int64 {
	t.Helper()
	var out struct{ Calls int64 }
	getJSON(t, e.llmURL+"/_calls", &out)
	return out.Calls
}

func TestKind(t *testing.T) {
	runSuite(t, newKindEnv(t))
}

func getJSON(t *testing.T, url string, out any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET %s: %d %s", url, resp.StatusCode, body)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
}

func kubectl(t *testing.T, ns string, args ...string) (string, error) {
	t.Helper()
	out, err := exec.Command("kubectl", append([]string{"-n", ns}, args...)...).Output()
	return string(out), err
}

// secretValue reads one key of a Secret.
func secretValue(t *testing.T, ns, name, key string) string {
	t.Helper()
	out, err := kubectl(t, ns, "get", "secret", name, "-o", "jsonpath={.data."+key+"}")
	if err != nil || out == "" {
		t.Fatalf("read %s/%s in %s: %v", name, key, ns, err)
	}
	b, err := base64.StdEncoding.DecodeString(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// forward starts kubectl port-forward to a Service and returns "127.0.0.1:<port>".
func forward(t *testing.T, ns, service string, remotePort int) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()

	cmd := exec.Command("kubectl", "-n", ns, "port-forward", "svc/"+service, strconv.Itoa(port)+":"+strconv.Itoa(remotePort))
	if err := cmd.Start(); err != nil {
		t.Fatalf("kubectl port-forward %s: %v", service, err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })

	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			c.Close()
			return addr
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("port-forward to %s did not become ready", service)
	return ""
}

func newKindEnv(t *testing.T) *kindEnv {
	ns := os.Getenv("RUPI_E2E_NAMESPACE")
	if ns == "" {
		ns = "rupi-dev"
	}
	if _, err := exec.LookPath("kubectl"); err != nil {
		t.Skip("kubectl is not installed")
	}
	if _, err := kubectl(t, ns, "get", "deploy/channel-adapter"); err != nil {
		t.Skipf("Rupi is not deployed in namespace %s (run: USE_FAKES=1 scripts/kind-deploy.sh %s): %v", ns, ns, err)
	}
	if _, err := kubectl(t, ns, "get", "deploy/fake-telegram"); err != nil {
		t.Fatalf("the fakes are not deployed; redeploy with USE_FAKES=1 scripts/kind-deploy.sh %s", ns)
	}

	e := &kindEnv{secret: secretValue(t, ns, "rupi-secrets", "TELEGRAM_WEBHOOK_SECRET")}
	e.adapterURL = "http://" + forward(t, ns, "channel-adapter", 8080)
	e.telegramURL = "http://" + forward(t, ns, "fake-telegram", 8081)
	e.llmURL = "http://" + forward(t, ns, "fake-llm", 8081)

	// PostgreSQL: the services' own connection string, pointed at the forwarded port.
	u, err := url.Parse(secretValue(t, ns, "rupi-secrets", "DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	u.Host = forward(t, ns, "postgres", 5432)
	e.db, err = storage.Connect(context.Background(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.db.Close)

	// TransactionService, reached as another service would: with mTLS using a
	// service certificate when the chart has it on, otherwise in plaintext.
	creds := credentials.TransportCredentials(insecure.NewCredentials())
	if _, err := kubectl(t, ns, "get", "secret", "conversation-service-tls"); err == nil {
		dir := t.TempDir()
		for file, key := range map[string]string{"tls.crt": `tls\.crt`, "tls.key": `tls\.key`, "ca.crt": `ca\.crt`} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(secretValue(t, ns, "conversation-service-tls", key)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if creds, err = grpcx.ClientCredentials(dir); err != nil {
			t.Fatal(err)
		}
	}
	txAddr := forward(t, ns, "transaction-service", 9090)
	conn, err := grpc.NewClient(txAddr, grpcx.DialOptions(transaction.ClientOptions(),
		grpc.WithTransportCredentials(creds),
		// The certificate names the Service, not the forwarded local address.
		grpc.WithAuthority(fmt.Sprintf("transaction-service.%s.svc.cluster.local", ns)))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	e.txs = transaction.NewClient(transactionv1.NewTransactionServiceClient(conn))
	return e
}
