//go:build integration

// Package integration holds the project's integration and end-to-end tests,
// kept separate from the packages under test. They are excluded from the
// default build by the `integration` tag; run them with `make test-integration`
// (or `go test -tags=integration ./...`).
//
// Two harnesses live here, both on a throwaway Postgres database per test:
//   - newTestDB opens a real, migrated database in-process for storage-level
//     integration tests.
//   - startServer builds and runs the actual server binary, then drives it over
//     real HTTP for black-box end-to-end tests.
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/lennardclaproth/ta11y/internal/storage"
	"github.com/lennardclaproth/ta11y/migrations"
)

// ---------------------------------------------------------------------------
// One-time build of the server binary, shared by all end-to-end tests.
// ---------------------------------------------------------------------------

var (
	buildDir  string
	buildOnce sync.Once
	builtBin  string
	buildErr  error
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ta11y-itest-bin")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create build dir: %v\n", err)
		os.Exit(1)
	}
	buildDir = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	terminatePostgresContainer()
	os.Exit(code)
}

// serverBinary builds the application binary once per test run and returns its
// path. The build is lazy, so storage-only runs never pay for it.
func serverBinary(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		name := "ta11y-server"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		builtBin = filepath.Join(buildDir, name)
		cmd := exec.Command("go", "build", "-o", builtBin, "github.com/lennardclaproth/ta11y/cmd/ta11y")
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("build server binary: %w\n%s", err, out)
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return builtBin
}

// ---------------------------------------------------------------------------
// Spawned server (black-box end-to-end).
// ---------------------------------------------------------------------------

type testServer struct {
	baseURL string
	log     *safeBuffer
}

// startServer launches the real server binary against a throwaway Postgres
// database and waits until it is healthy. The server migrates the database itself.
// The process is killed on cleanup.
func startServer(t *testing.T) *testServer {
	t.Helper()
	bin := serverBinary(t)
	dsn := createTestDatabase(t)

	workDir := t.TempDir() // holds config.yaml; becomes the server's working dir
	dataDir := t.TempDir() // disk storage
	port := freePort(t)
	writeConfig(t, workDir, port, dsn, dataDir)

	logBuf := &safeBuffer{}
	cmd := exec.Command(bin)
	cmd.Dir = workDir
	// Keep the APM agent inert: there is no APM server in tests.
	cmd.Env = append(os.Environ(), "ELASTIC_APM_ACTIVE=false")
	cmd.Stdout = logBuf
	cmd.Stderr = logBuf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start server: %v", err)
	}
	// Registered after the database and t.TempDir cleanups, so it runs first (LIFO):
	// the process is killed and reaped before its database and temp dirs are removed.
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})

	ts := &testServer{
		baseURL: fmt.Sprintf("http://127.0.0.1:%d", port),
		log:     logBuf,
	}
	ts.waitForHealth(t)
	return ts
}

func (ts *testServer) waitForHealth(t *testing.T) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(ts.baseURL + "/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("server did not become healthy within 30s\n--- server log ---\n%s", ts.log.String())
}

func (ts *testServer) get(t *testing.T, path string) (int, []byte) {
	t.Helper()
	resp, err := http.Get(ts.baseURL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body of GET %s: %v", path, err)
	}
	return resp.StatusCode, body
}

func (ts *testServer) postJSON(t *testing.T, path string, payload any) (int, []byte) {
	t.Helper()
	buf, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	resp, err := http.Post(ts.baseURL+path, "application/json", bytes.NewReader(buf))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body of POST %s: %v", path, err)
	}
	return resp.StatusCode, body
}

// send makes a request with any method; payload nil sends no body.
func (ts *testServer) send(t *testing.T, method, path string, payload any) (int, []byte) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		buf, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		body = bytes.NewReader(buf)
	}
	req, err := http.NewRequest(method, ts.baseURL+path, body)
	if err != nil {
		t.Fatalf("build %s %s: %v", method, path, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body of %s %s: %v", method, path, err)
	}
	return resp.StatusCode, out
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve free port: %v", err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

func writeConfig(t *testing.T, dir string, port int, dsn, dataDir string) {
	t.Helper()
	// host 127.0.0.1: listen on loopback only, which is all the tests use. Listening on
	// every interface makes Windows Firewall prompt for each freshly built binary.
	const tmpl = `server:
  environment: test
  host: 127.0.0.1
  port: %d
database:
  connection_string: "%s"
logging:
  level: error
apm:
  server_url: "http://localhost:8200"
  service_name: "ta11y-itest"
  environment: test
  log_level: error
  transaction_sample_rate: 0
disk_storage:
  base_path: "%s"
providers:
  marketstack:
    base_uri: ""
  alphavantage:
    base_uri: ""
`
	content := fmt.Sprintf(tmpl, port, dsn, filepath.ToSlash(dataDir))
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(content), 0o600); err != nil {
		t.Fatalf("write config.yaml: %v", err)
	}
}

// safeBuffer is a goroutine-safe buffer: os/exec writes to it from a copy
// goroutine while the test may read it on failure.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// ---------------------------------------------------------------------------
// In-process database (storage-level integration).
// ---------------------------------------------------------------------------

// newTestDB opens a throwaway Postgres database with the real embedded migrations
// applied, through the same storage.NewDB constructor and migration SQL as
// production. Every test gets an empty schema of its own.
func newTestDB(t *testing.T) *storage.DB {
	t.Helper()

	db := storage.NewDB(createTestDatabase(t))
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test db: %v", err)
		}
	})

	provider, err := goose.NewProvider(goose.DialectPostgres, db.DB.DB, migrations.GetFS())
	if err != nil {
		t.Fatalf("create migration provider: %v", err)
	}
	if _, err := provider.Up(context.Background()); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return db
}

// table names a table for raw test SQL the way the stores do.
func table(schema, name string) string {
	return schema + "." + name
}

// postgresDSNEnv names the environment variable that points the harness at an
// existing Postgres server instead of a container. It takes the same URL DSN as
// the server's database.connection_string (and the Makefile's DATABASE_URL); the
// database it names only has to exist and allow CREATE DATABASE, because every
// test gets a throwaway database of its own.
const postgresDSNEnv = "TA11Y_TEST_POSTGRES_DSN"

// postgresImage matches the major version production runs on (Cloud SQL Postgres 16).
const postgresImage = "postgres:16-alpine"

// postgresContainerStartTimeout covers a first-run image pull as well as startup.
const postgresContainerStartTimeout = 5 * time.Minute

// postgresContainerStopTimeout bounds stopping and removing the container at the end of the run.
const postgresContainerStopTimeout = time.Minute

// The Testcontainers Postgres server shared by every test in the binary. It is
// started on first use, so a run that needs no database never touches Docker, and
// a failed start is remembered rather than retried per test.
var (
	postgresOnce      sync.Once
	postgresContainer *tcpostgres.PostgresContainer
	postgresDSN       string
	postgresErr       error
)

// postgresServerDSN returns the DSN of the Postgres server the run uses:
// TA11Y_TEST_POSTGRES_DSN when set, otherwise the shared container. When the
// container cannot start the test skips, or fails when CI is true so database
// coverage cannot silently disappear from the pipeline.
func postgresServerDSN(t *testing.T) string {
	t.Helper()
	if dsn := os.Getenv(postgresDSNEnv); dsn != "" {
		return dsn
	}
	postgresOnce.Do(startPostgresContainer)
	if postgresErr != nil {
		msg := fmt.Sprintf("no Postgres server for this test: %v; start Docker or set %s", postgresErr, postgresDSNEnv)
		if ci, _ := strconv.ParseBool(os.Getenv("CI")); ci {
			t.Fatal(msg)
		}
		t.Skip(msg)
	}
	return postgresDSN
}

func startPostgresContainer() {
	// Testcontainers panics instead of returning an error on some paths when no
	// Docker host can be found.
	defer func() {
		if r := recover(); r != nil {
			postgresErr = fmt.Errorf("start Postgres container: %v\n%s", r, debug.Stack())
		}
		if postgresErr == nil && postgresDSN == "" {
			postgresErr = errors.New("start Postgres container: no DSN was produced")
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), postgresContainerStartTimeout)
	defer cancel()

	ctr, err := tcpostgres.Run(ctx, postgresImage,
		tcpostgres.WithDatabase("postgres"),
		tcpostgres.BasicWaitStrategies(),
		// Publish on loopback only: the server runs with the module's default
		// credentials, so it must not be reachable from the network.
		testcontainers.WithHostConfigModifier(func(hc *container.HostConfig) {
			hc.PortBindings = network.PortMap{
				network.MustParsePort("5432/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}},
			}
		}),
	)
	if ctr != nil {
		postgresContainer = ctr
	}
	if err != nil {
		postgresErr = fmt.Errorf("start Postgres container: %w", err)
		return
	}
	postgresDSN, err = ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		postgresErr = fmt.Errorf("read Postgres container DSN: %w", err)
	}
}

// terminatePostgresContainer stops the shared container, if one was started.
// Ryuk reaps it as well when the binary dies before TestMain gets here.
func terminatePostgresContainer() {
	if postgresContainer == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), postgresContainerStopTimeout)
	defer cancel()
	if err := postgresContainer.Terminate(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "terminate Postgres container: %v\n", err)
	}
}

// postgresDBSeq keeps the throwaway database names apart within one run.
var postgresDBSeq atomic.Uint64

// createTestDatabase creates an empty throwaway database on the run's Postgres
// server, drops it again on cleanup, and returns its DSN.
func createTestDatabase(t *testing.T) string {
	t.Helper()

	serverDSN := postgresServerDSN(t)
	name := fmt.Sprintf("ta11y_test_%d_%d", os.Getpid(), postgresDBSeq.Add(1))

	admin, err := sqlx.Connect("postgres", serverDSN)
	if err != nil {
		t.Fatalf("connect to test Postgres server: %v", err)
	}
	if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
		_ = admin.Close()
		t.Fatalf("create test database %s: %v", name, err)
	}
	if err := admin.Close(); err != nil {
		t.Fatalf("close admin connection: %v", err)
	}
	t.Cleanup(func() { dropTestDatabase(t, serverDSN, name) })

	u, err := url.Parse(serverDSN)
	if err != nil {
		t.Fatalf("parse test Postgres DSN: %v", err)
	}
	u.Path = "/" + name
	return u.String()
}

func dropTestDatabase(t *testing.T, dsn, name string) {
	t.Helper()

	admin, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Errorf("connect to drop test database %s: %v", name, err)
		return
	}
	defer func() {
		if err := admin.Close(); err != nil {
			t.Errorf("close admin connection: %v", err)
		}
	}()
	// FORCE because a connection the pool had not closed yet would otherwise
	// leave the database behind for the next run to trip over.
	if _, err := admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)"); err != nil {
		t.Errorf("drop test database %s: %v", name, err)
	}
}
