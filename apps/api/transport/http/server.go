package http

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/lennardclaproth/ta11y/internal/logging"
	"go.elastic.co/apm/module/apmhttp/v2"
	"go.elastic.co/apm/v2"
)

type Server struct {
	addr        string
	router      *Router
	log         logging.Logger
	mux         *http.ServeMux
	corsOrigins []string

	apiPrefix string
	site      http.Handler

	// publicPaths are endpoints that authenticate with a bearer token or OAuth client
	// parameters rather than the session cookie; see WithPublicEndpoints.
	publicPaths []string
}

// ServerOption configures optional Server behaviour.
type ServerOption func(*Server)

// WithSite serves site (the web app) at the root and moves the API under apiPrefix, so one
// origin carries both. The prefix is stripped before the API's middleware and routes run,
// which therefore see the same paths as without a site.
func WithSite(apiPrefix string, site http.Handler) ServerOption {
	return func(s *Server) {
		s.apiPrefix = strings.TrimSuffix(apiPrefix, "/")
		s.site = site
	}
}

// WithPublicEndpoints marks paths (exact, or a prefix when ending in "/") that do not
// authenticate with the session cookie: the MCP endpoint and the OAuth endpoints AI
// clients call. They carry no ambient authority, so they skip the cookie origin check
// and answer CORS for any origin without credentials, which browser-based MCP clients
// need.
func WithPublicEndpoints(paths ...string) ServerOption {
	return func(s *Server) {
		s.publicPaths = append(s.publicPaths, paths...)
	}
}

const (
	readTimeout       = 15 * time.Second
	readHeaderTimeout = 5 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 60 * time.Second
)

// NewServer creates and returns a new Server for the given address and database.
// corsOrigins are the browser origins permitted to call the API cross-origin.
func NewServer(addr string, router *Router, log logging.Logger, corsOrigins []string, options ...ServerOption) *Server {
	s := &Server{
		addr:        addr,
		router:      router,
		log:         log,
		mux:         http.NewServeMux(),
		corsOrigins: corsOrigins,
	}
	for _, option := range options {
		option(s)
	}

	s.registerRoutes()
	return s
}

// swaggerURL is the browsable Swagger address for a listen address; an empty or
// wildcard host is shown as localhost.
func swaggerURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://localhost" + addr + "/swagger/index.html"
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port) + "/swagger/index.html"
}

// Run starts the http server on the address provided
func (s *Server) Run(ctx context.Context) error {
	handler := apmhttp.Wrap(s.mux, apmhttp.WithServerRequestIgnorer(func(r *http.Request) bool {
		if shouldIgnoreAPMServerRequest(r) {
			return true
		}
		return apm.DefaultTracer().IgnoredTransactionURL(r.URL)
	}))
	handler = WithRequestIdentifiers()(handler)
	// Origin is checked inside CORS so preflight is still answered, but before routing
	// so a rejected cross-site mutation never reaches a handler.
	cookieAuthenticated := WithCORS(s.corsOrigins)(WithOriginCheck(s.corsOrigins)(handler))
	handler = s.withPublicEndpoints(cookieAuthenticated, WithPublicCORS()(handler))
	handler = s.withSite(handler)

	server := s.newHTTPServer(handler)

	s.log.Info(context.Background(),
		"ta11y is listening for incoming requests...",
		"addr", s.addr,
		"swagger_url", swaggerURL(s.addr),
	)
	// Run server in a goroutine
	errChan := make(chan error, 1)
	go func() {
		errChan <- server.ListenAndServe()
	}()

	// Wait for interrupt or server error
	select {
	case <-ctx.Done():
		s.log.Info(ctx, "Shutting down gracefully...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			s.log.Error(ctx, "graceful shutdown failed", err)
			return err
		}
		s.log.Info(ctx, "Server stopped cleanly.")
		return nil
	case err := <-errChan:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.log.Error(ctx, "server failed", err)
			return err
		}
		return nil
	}
}

// shouldIgnoreAPMServerRequest returns true for requests that should not create APM server transactions.
func shouldIgnoreAPMServerRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(r.Method), http.MethodGet) {
		if strings.TrimSpace(r.Pattern) == "GET /ws/accounts/{account_id}" {
			return true
		}
		if strings.HasPrefix(strings.TrimSpace(r.URL.Path), "/ws/accounts/") {
			return true
		}
	}
	return false
}

func (s *Server) newHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              s.addr,
		Handler:           handler,
		ReadTimeout:       readTimeout,
		ReadHeaderTimeout: readHeaderTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
}

// withSite mounts api under the API prefix next to the web app, when a site is configured.
func (s *Server) withSite(api http.Handler) http.Handler {
	if s.site == nil {
		return api
	}
	root := http.NewServeMux()
	root.Handle(s.apiPrefix+"/", http.StripPrefix(s.apiPrefix, api))
	// OAuth and protected-resource metadata are looked up at the host's root
	// (RFC 8414, RFC 9728), whatever path the API itself sits under. Only the public
	// well-known paths the API serves go there; any other /.well-known/ file is the site's.
	for _, p := range s.publicPaths {
		if strings.HasPrefix(p, "/.well-known/") {
			root.Handle(p, api)
		}
	}
	root.Handle("/", s.site)
	return root
}

// withPublicEndpoints sends requests for the public endpoints through public and
// everything else through cookieAuthenticated.
func (s *Server) withPublicEndpoints(cookieAuthenticated, public http.Handler) http.Handler {
	if len(s.publicPaths) == 0 {
		return cookieAuthenticated
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublicPath(r.URL.Path, s.publicPaths) {
			public.ServeHTTP(w, r)
			return
		}
		cookieAuthenticated.ServeHTTP(w, r)
	})
}

func isPublicPath(path string, publicPaths []string) bool {
	for _, p := range publicPaths {
		if strings.HasSuffix(p, "/") {
			if strings.HasPrefix(path, p) {
				return true
			}
			continue
		}
		if path == p {
			return true
		}
	}
	return false
}

func (s *Server) registerRoutes() {
	if s.router == nil {
		panic("router is nil")
	}
	s.router.Register(s.mux)
}
