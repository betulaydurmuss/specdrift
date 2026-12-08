package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/betulaydurmuss/specdrift/internal/demo"
	"github.com/betulaydurmuss/specdrift/internal/logging"
	"github.com/betulaydurmuss/specdrift/internal/mock"
	"github.com/betulaydurmuss/specdrift/internal/server"
	"github.com/betulaydurmuss/specdrift/internal/spec"
)

func init() {
	register(command{"serve", "host the panel and a mock of the newest version", serve})
	register(command{"mock", "serve one description as a mock API", mockCmd})
}

func serve(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("serve", stderr, "file...")
	addr := fs.String("addr", "127.0.0.1:8747", "panel listen address")
	mockAddr := fs.String("mock-addr", "127.0.0.1:8748", "also serve the mock on its own address (empty: only under /mock/)")
	listenAny := fs.Bool("listen-any", false, "permit addresses other than loopback")
	token := fs.String("token", os.Getenv("SPECDRIFT_TOKEN"), "token for the panel API and /mock/ (default $SPECDRIFT_TOKEN)")
	validate := fs.Bool("validate", true, "refuse mock requests that do not match the description")
	interval := fs.Duration("interval", 2*time.Second, "how often to look for changed files")
	demoMode := fs.Bool("demo", false, "serve three invented versions of an API and invented traffic")
	every := fs.Duration("demo-every", 3*time.Second, "average gap between invented requests")
	logFormat := fs.String("log-format", "text", "log format: text or json")
	logLevel := fs.String("log-level", "info", "log level")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*demoMode && fs.NArg() == 0 {
		fs.Usage()
		return errUsage
	}
	for _, a := range []string{*addr, *mockAddr} {
		if a == "" {
			continue
		}
		if err := checkAddr(a, *listenAny); err != nil {
			return err
		}
	}
	if *listenAny && *token == "" {
		return errors.New("-listen-any needs -token (or $SPECDRIFT_TOKEN): the panel shows the whole description")
	}
	log, err := logging.New(stderr, *logFormat, *logLevel)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var eds *server.Editions
	meta := server.Meta{Version: version, Started: time.Now().UTC(), Mode: "files", Validate: *validate, MockAddr: *mockAddr}
	if *demoMode {
		specs, err := demo.Load()
		if err != nil {
			return err
		}
		eds, meta.Mode = server.Fixed(specs), "demo"
	} else {
		if eds, err = server.Open(fs.Args()); err != nil {
			return err
		}
	}
	newest, _ := eds.Get(-1)
	m := mock.New(newest, mock.Options{Validate: *validate})
	eds.OnChange = func(s *spec.Spec) {
		m.Swap(s)
		log.Info("description reloaded", "title", s.Title, "version", s.Version)
	}
	if !*demoMode {
		go eds.Watch(ctx, *interval, func(path string, err error) {
			log.Warn("reload failed; keeping the last good version", "file", path, "err", err)
		})
	} else {
		seed := uint64(time.Now().UnixNano()) //nolint:gosec // seed only
		demo.Warm(m, 40, seed)
		go demo.Traffic(ctx, m, *every, seed)
	}

	servers := []*http.Server{{
		Addr:              *addr,
		Handler:           server.New(server.Options{Editions: eds, Mock: m, Log: log, Token: *token, Meta: meta}),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}}
	if *mockAddr != "" {
		servers = append(servers, &http.Server{Addr: *mockAddr, Handler: m, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute})
	}
	errc := make(chan error, len(servers))
	for i, srv := range servers {
		ln, err := net.Listen("tcp", srv.Addr)
		if err != nil {
			return err
		}
		if i == 0 {
			link := panelURL(ln.Addr().String(), *token)
			log.Info("panel", "url", link, "mode", meta.Mode, "editions", eds.Len())
			fmt.Fprintf(stdout, "panel: %s\n", link)
		} else {
			log.Info("mock", "url", "http://"+ln.Addr().String()+"/", "validate", *validate)
			fmt.Fprintf(stdout, "mock:  http://%s/\n", ln.Addr())
		}
		go func(srv *http.Server, ln net.Listener) { errc <- srv.Serve(ln) }(srv, ln)
	}
	return wait(ctx, errc, servers...)
}

func mockCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("mock", stderr, "file")
	addr := fs.String("addr", "127.0.0.1:8748", "listen address")
	listenAny := fs.Bool("listen-any", false, "permit an address other than loopback")
	validate := fs.Bool("validate", true, "refuse requests that do not match the description")
	delay := fs.Duration("delay", 0, "add this much latency to every response")
	interval := fs.Duration("interval", 2*time.Second, "how often to look for a changed file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errUsage
	}
	if err := checkAddr(*addr, *listenAny); err != nil {
		return err
	}
	eds, err := server.Open(fs.Args())
	if err != nil {
		return err
	}
	s, _ := eds.Get(0)
	m := mock.New(s, mock.Options{Validate: *validate, Delay: *delay})
	log := slog.New(slog.NewTextHandler(stderr, nil))
	eds.OnChange = func(s *spec.Spec) {
		m.Swap(s)
		log.Info("description reloaded", "version", s.Version)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go eds.Watch(ctx, *interval, func(path string, err error) { log.Warn("reload failed", "file", path, "err", err) })
	entries, cancel := m.Subscribe()
	defer cancel()
	go func() {
		for e := range entries {
			line := fmt.Sprintf("%s %-6s %-40s %d %s", e.Time.Format("15:04:05"), e.Method, clip(e.Path+query(e.Query), 40), e.Status, e.Source)
			if len(e.Problems) > 0 {
				line += ": " + strings.Join(e.Problems, "; ")
			}
			fmt.Fprintln(stdout, line)
		}
	}()
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "mock of %s %s on http://%s/ (%d operations)\n", s.Title, s.Version, ln.Addr(), len(s.Ops))
	srv := &http.Server{Handler: m, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	return wait(ctx, errc, srv)
}

func query(q string) string {
	if q == "" {
		return ""
	}
	return "?" + q
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n-3] + "..."
	}
	return s
}

func wait(ctx context.Context, errc chan error, servers ...*http.Server) error {
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var errs []error
	for _, s := range servers {
		errs = append(errs, s.Shutdown(shutdown))
	}
	return errors.Join(errs...)
}

// checkAddr refuses an address outside loopback unless allowed.
func checkAddr(addr string, any bool) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("listen address %q: %w", addr, err)
	}
	if any || strings.EqualFold(host, "localhost") {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("refusing to listen on %q: use a loopback address or pass -listen-any", addr)
}

func panelURL(addr, token string) string {
	u := url.URL{Scheme: "http", Host: addr, Path: "/"}
	if token != "" {
		u.RawQuery = url.Values{"token": {token}}.Encode()
	}
	return u.String()
}
