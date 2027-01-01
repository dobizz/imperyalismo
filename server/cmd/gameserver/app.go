package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/anticheat"
	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/bots/driver"
	"github.com/dobizz/imperyalismo/server/internal/bots/planner"
	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/gateway"
	"github.com/dobizz/imperyalismo/server/internal/httpapi"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/match/ruleset"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/notify"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const shutdownTimeout = 10 * time.Second

// app is a server that has bound its addresses but does not answer requests yet.
type app struct {
	logger  *slog.Logger
	db      *pgxpool.Pool
	public  *endpoint
	metrics *endpoint
	matches *match.Host
	sockets *gateway.Gateway
	bots    *driver.Driver
	signals *anticheat.Recorder
	alerts  *notify.Notifier
	calls   *mcpserver.CallLog
	// payments is nil while no payment provider is configured.
	payments reconciler
}

// endpoint is an HTTP server on an address of its own.
type endpoint struct {
	name     string
	server   *http.Server
	listener net.Listener
	// cut ends all requests. They see its argument as the cause, which tells this from a client that left.
	cut context.CancelCauseFunc
}

var errCut = errors.New("the server stops and waits no longer for this request")

// stop lets the requests end until ctx does, and then ends them.
func (e *endpoint) stop(ctx context.Context) error {
	err := e.server.Shutdown(ctx)
	if err == nil {
		return nil
	}
	e.cut(errCut) // Before the connections close.
	return errors.Join(fmt.Errorf("shut down %s: %w", e.name, err), e.server.Close())
}

func run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	a, err := newApp(ctx, cfg, logger)
	if err != nil {
		return err
	}
	return a.serve(ctx)
}

func newApp(ctx context.Context, cfg config.Config, logger *slog.Logger) (*app, error) {
	set, err := loadContent(cfg.ContentDir)
	if err != nil {
		return nil, fmt.Errorf("load CONTENT_DIR: %w", err)
	}
	if err := bots.CheckLevels(set); err != nil {
		return nil, fmt.Errorf("load CONTENT_DIR: %w", err)
	}
	away, err := bots.CaretakerAfter(set)
	if err != nil {
		return nil, fmt.Errorf("load CONTENT_DIR: %w", err)
	}
	// This does not connect, so the server starts and stays alive without a
	// database. /readyz reports whether the database can be reached.
	db, err := store.OpenPool(ctx, cfg.DatabaseURL.Reveal())
	if err != nil {
		return nil, err
	}
	metrics := telemetry.NewMetrics()
	data := store.New(db)
	login := auth.New(auth.Config{
		Issuer:       cfg.OIDCIssuer,
		ClientID:     cfg.OIDCClientID,
		ClientSecret: cfg.OIDCClientSecret.Reveal(),
		PublicURL:    cfg.PublicURL,
	}, data, logger)
	var host *match.Host
	signals := anticheat.New(anticheat.Config{
		Store: data, Logger: logger,
		Running: func() []store.MatchID { return slices.Collect(maps.Keys(host.Matches())) },
	})
	host = match.NewHost(match.HostConfig{
		Store: data, Rules: ruleset.New(set), CaretakerAfter: kernel.Tick(away) * kernel.Tick(kernel.Governance), Logger: logger,
		Metrics: metrics.Matches(), Trades: signals,
	})
	roomsConfig := lobbyConfig(set)
	roomsConfig.SeatsChanged = host.SeatsChanged
	rooms := lobby.New(data, billing.NewEntitlements(data), roomsConfig)
	limits := gateway.NewLimits(nil) // Shared, because a bot has the limits of a player.
	sockets := gateway.New(gateway.Config{
		PublicURL: cfg.PublicURL, Store: data, Gate: login, Lobby: rooms, Running: runningOn(host), Logger: logger,
		Limits: limits, Signals: signals,
	})
	players := driver.New(driver.Config{
		Matches: botMatches(host), Content: set, Limits: limits, Brain: planner.New,
		Caretaker: planner.Caretaker, Metrics: metrics.Bots(), Logger: logger,
	})
	catalogue := httpapi.NewCatalogue(set, login)
	features := []httpapi.Routes{login, httpapi.NewMatches(rooms, login, logger), catalogue, httpapi.NewEncyclopedia(set, login), httpapi.NewModeration(data, login, logger), sockets}
	mail, err := mailSender(cfg, logger)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("set up email: %w", err)
	}
	features = append(features, notify.NewRoutes(data, login, cfg.SMTPAddr != "", logger))
	alerts := notify.New(notify.Config{
		Store: data, Matches: alertMatches(host), Sender: mail, PublicURL: cfg.PublicURL, Metrics: metrics.Alerts(), Logger: logger,
	})
	payments, err := newPayments(cfg, data, logger)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("set up payments: %w", err)
	}
	features = append(features, billing.NewRoutes(payments, login))
	agentMetrics := metrics.Agents()
	calls := mcpserver.NewCallLog(data, logger, agentMetrics.Dropped)
	page, agents, err := newAgents(cfg, data, host, sockets, limits, calls, agentMetrics, catalogue.JSON(), login, logger)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("set up agent access: %w", err)
	}
	features = append(features, page)
	if agents != nil {
		features = append(features, agents)
	}
	handler := telemetry.Middleware(logger, metrics, httpapi.NewHandler(db, cfg.PublicURL, features...))
	public, err := listen(ctx, "public", cfg.HTTPAddr, handler, logger)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("listen on HTTP_ADDR: %w", err)
	}
	private, err := listen(ctx, "metrics", cfg.MetricsAddr, metrics.Handler(), logger)
	if err != nil {
		db.Close()
		return nil, errors.Join(fmt.Errorf("listen on METRICS_ADDR: %w", err), public.listener.Close())
	}
	a := &app{logger: logger, db: db, public: public, metrics: private, matches: host, sockets: sockets, bots: players, signals: signals, alerts: alerts, calls: calls}
	if payments.Open() {
		a.payments = payments
	}
	return a, nil
}

// mailSender returns what sends the emails of alerts.
func mailSender(cfg config.Config, logger *slog.Logger) (notify.Sender, error) {
	if cfg.SMTPAddr == "" {
		return notify.LogSender{Logger: logger}, nil
	}
	return notify.NewSMTP(cfg.SMTPAddr, cfg.SMTPUsername, cfg.SMTPPassword.Reveal(), cfg.MailFrom)
}

func loadContent(dir string) (*content.Set, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return content.Load(root.FS())
}

func lobbyConfig(set *content.Set) lobby.Config {
	cfg := lobby.Config{ContentHash: set.Hash[:], RulesetVersion: ruleset.Version, NationNames: map[string]string{}}
	for key, nation := range set.Playable() {
		cfg.Nations = append(cfg.Nations, key)
		cfg.NationNames[key] = nation.Name
	}
	for key, nation := range set.Nations.All() {
		if nation.Minor {
			cfg.Minor = append(cfg.Minor, lobby.Nation{Key: key, Name: nation.Name})
		}
	}
	return cfg
}

func listen(ctx context.Context, name, addr string, handler http.Handler, logger *slog.Logger) (*endpoint, error) {
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	// Not the end of ctx, because requests may go on for a moment while the server shuts down.
	requests, cut := context.WithCancelCause(context.WithoutCancel(ctx))
	return &endpoint{
		name:     name,
		listener: listener,
		cut:      cut,
		server: &http.Server{
			Handler:           handler,
			BaseContext:       func(net.Listener) context.Context { return requests },
			ReadHeaderTimeout: 5 * time.Second,
			ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
		},
	}, nil
}

// serve answers requests until ctx ends or an endpoint fails, then shuts both down.
func (a *app) serve(ctx context.Context) error {
	defer a.db.Close()

	// Work in the background ends before the database closes.
	background, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer stop()
	wg.Go(func() { a.matches.Run(background) })
	wg.Go(func() { a.sockets.Run(background) }) // Shutdown below does not know about sockets.
	wg.Go(func() { a.bots.Run(background) })
	wg.Go(func() { a.signals.Run(background) })
	wg.Go(func() { a.alerts.Run(background) })
	// This one goes on until the last request is answered, so that nothing that an agent did is missing.
	recording, stopRecording := context.WithCancel(context.WithoutCancel(ctx))
	defer stopRecording()
	wg.Go(func() { a.calls.Run(recording) })
	if a.payments != nil {
		wg.Go(func() { keepReconciling(background, a.payments, reconcileEvery, a.logger) })
	}

	// The public endpoint stops first, so its last requests can still be measured.
	endpoints := []*endpoint{a.public, a.metrics}
	failed := make(chan error, len(endpoints))
	for _, e := range endpoints {
		go func() {
			if err := e.server.Serve(e.listener); !errors.Is(err, http.ErrServerClosed) {
				failed <- fmt.Errorf("serve %s: %w", e.name, err)
			}
		}()
		a.logger.Info("listening", "endpoint", e.name, "addr", e.listener.Addr().String())
	}

	var errs []error
	select {
	case err := <-failed:
		errs = append(errs, err)
	case <-ctx.Done():
	}
	a.logger.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	for _, e := range endpoints {
		errs = append(errs, e.stop(shutdownCtx))
	}
	return errors.Join(errs...)
}
