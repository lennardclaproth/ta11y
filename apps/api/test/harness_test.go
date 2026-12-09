//go:build integration

// Package integration holds the project's integration and end-to-end tests,
// kept separate from the packages under test. They are excluded from the
// default build by the `integration` tag; run them with `make test-integration`
// (or `go test -tags=integration ./...`).
//
// Two harnesses live here:
//   - newSQLiteDB / eachDialect build a real, migrated database in-process for
//     storage-level integration tests.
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
			buildErr = fmt.Errorf("build server binary: %v\n%s", err, out)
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

// startServer launches the real server binary against a throwaway SQLite
// database and waits until it is healthy. The process is killed on cleanup.
func startServer(t *testing.T) *testServer {
	t.Helper()
	bin := serverBinary(t)

	workDir := t.TempDir() // holds config.yaml; becomes the server's working dir
	dataDir := t.TempDir() // holds the SQLite DB and disk storage
	dbPath := filepath.Join(dataDir, "app.db")
	port := freePort(t)
	writeConfig(t, workDir, port, dbPath, dataDir)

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
	// Registered after t.TempDir cleanups, so it runs first (LIFO): the process
	// is killed and reaped before the temp dirs are removed.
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

func writeConfig(t *testing.T, dir string, port int, dbPath, dataDir string) {
	t.Helper()
	// host 127.0.0.1: listen on loopback only, which is all the tests use. Listening on
	// every interface makes Windows Firewall prompt for each freshly built binary.
	const tmpl = `server:
  environment: test
  host: 127.0.0.1
  port: %d
database:
  type: sqlite3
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
	content := fmt.Sprintf(tmpl, port, filepath.ToSlash(dbPath), filepath.ToSlash(dataDir))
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

// newSQLiteDB opens a throwaway SQLite database in a temp directory, applies the
// real embedded migrations, and registers cleanup. It uses the same
// storage.NewDB constructor as production and the same embedded migration SQL
// (migrations.GetFS), run through a quiet goose provider.
func newSQLiteDB(t *testing.T) *storage.DB {
	t.Helper()

	// A temp file, not ":memory:": modernc/sqlite gives each pooled connection
	// its own in-memory database, so migrations applied on one connection would
	// be invisible to the next. t.TempDir is removed for us after the test.
	dsn := filepath.Join(t.TempDir(), "test.db")
	db := storage.NewDB(dsn, storage.Sqlite)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test db: %v", err)
		}
	})

	provider, err := goose.NewProvider(goose.DialectSQLite3, db.DB.DB, migrations.GetFS(storage.Sqlite))
	if err != nil {
		t.Fatalf("create migration provider: %v", err)
	}
	if _, err := provider.Up(context.Background()); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return db
}

// table names a table for raw test SQL the way the stores do: schema-qualified on
// Postgres, the flat name the SQLite migrations use otherwise.
func table(db *storage.DB, schema, pgTable, sqliteTable string) string {
	if db.DriverName() == string(storage.Sqlite) {
		return sqliteTable
	}
	return schema + "." + pgTable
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
// started on first use, so SQLite-only and end-to-end runs never touch Docker,
// and a failed start is remembered rather than retried per test.
var (
	postgresOnce      sync.Once
	postgresContainer *tcpostgres.PostgresContainer
	postgresDSN       string
	postgresErr       error
)

// postgresServerDSN returns the DSN of the Postgres server the run uses:
// TA11Y_TEST_POSTGRES_DSN when set, otherwise the shared container. When the
// container cannot start the test skips, or fails when CI is true so Postgres
// coverage cannot silently disappear from the pipeline.
func postgresServerDSN(t *testing.T) string {
	t.Helper()
	if dsn := os.Getenv(postgresDSNEnv); dsn != "" {
		return dsn
	}
	postgresOnce.Do(startPostgresContainer)
	if postgresErr != nil {
		msg := fmt.Sprintf("Postgres SQL is not covered by this run: %v; start Docker or set %s", postgresErr, postgresDSNEnv)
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

// newPostgresDB creates a throwaway database on the server dsn points at,
// applies the real embedded Postgres migrations, and drops it again on cleanup.
// It is the Postgres half of newSQLiteDB: same storage.NewDB constructor, same
// embedded migration SQL, so a store sees the dialect it runs against in
// production rather than a stand-in.
func newPostgresDB(t *testing.T, dsn string) *storage.DB {
	t.Helper()

	// A database per test, not a shared one: the SQLite half hands every test an
	// empty schema, and a store test that had to clean up after itself would be
	// testing something else.
	name := fmt.Sprintf("ta11y_test_%d_%d", os.Getpid(), postgresDBSeq.Add(1))

	admin, err := sqlx.Connect("postgres", dsn)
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

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse test Postgres DSN: %v", err)
	}
	u.Path = "/" + name
	db := storage.NewDB(u.String(), storage.Postgres)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test db: %v", err)
		}
		dropTestDatabase(t, dsn, name)
	})

	provider, err := goose.NewProvider(goose.DialectPostgres, db.DB.DB, migrations.GetFS(storage.Postgres))
	if err != nil {
		t.Fatalf("create migration provider: %v", err)
	}
	if _, err := provider.Up(context.Background()); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return db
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

// eachDialect runs fn as a subtest against every database dialect the
// environment can provide. SQLite always runs (in-process, no infra). Postgres
// runs against TA11Y_TEST_POSTGRES_DSN or a Testcontainers server, and skips
// loudly when neither is available, so a run that covered one dialect never
// reads as if it covered both (see docs/TESTING.md).
func eachDialect(t *testing.T, fn func(t *testing.T, db *storage.DB)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) { fn(t, newSQLiteDB(t)) })
	t.Run("postgres", func(t *testing.T) {
		fn(t, newPostgresDB(t, postgresServerDSN(t)))
	})
}
