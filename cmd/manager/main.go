// Command manager is the sample-user-manager binary: it serves GET /users and GET /audit, and turns
// each create-user-command into a stored user, events, an audit message and a session.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"github.com/yama6a/gokit/v2/httpserver"
	"github.com/yama6a/gokit/v2/pgstore"
	"github.com/yama6a/gokit/v2/promreg"
	"github.com/yama6a/gokit/v2/zapx"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"github.com/yama6a/cluster-sampleapp/api"
	"github.com/yama6a/cluster-sampleapp/data"
	"github.com/yama6a/cluster-sampleapp/internal/audit"
	"github.com/yama6a/cluster-sampleapp/internal/handler"
	"github.com/yama6a/cluster-sampleapp/internal/messages"
	"github.com/yama6a/cluster-sampleapp/internal/mq"
	"github.com/yama6a/cluster-sampleapp/internal/session"
	"github.com/yama6a/cluster-sampleapp/internal/store"
)

const (
	// maxUsers is small, so the eviction path runs soon after start.
	maxUsers = 10
	// dbPoolSize is at least 2, because pgstore.Migrate holds its advisory lock on one connection
	// while it migrates on another.
	dbPoolSize = 4
	// migrateLockKey is an arbitrary pg_advisory_lock key that every manager replica shares.
	migrateLockKey int64 = 3_033_533_152_586_779_334
)

func main() {
	cfg, err := parseConfig(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "manager:", err)
		os.Exit(1)
	}
	logger := zapx.New(zapx.Options{Level: cfg.LogLevel})
	defer func() { _ = logger.Sync() }()

	if err := run(cfg, logger); err != nil {
		logger.Fatal("startup failed", zap.Error(err))
	}
}

func run(cfg managerConfig, logger *zap.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := pgstore.Open(ctx, cfg.dsn(), dbPoolSize, logger)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	if err := pgstore.Migrate(ctx, db, data.FS, migrateLockKey, logger); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	st := store.New(db)

	rdb, err := openRedis(ctx, cfg.RedisAddr, cfg.RedisPassword)
	if err != nil {
		return fmt.Errorf("connect audit redis: %w", err)
	}
	defer func() { _ = rdb.Close() }()
	auditStore := audit.New(rdb)

	sdb, err := openRedis(ctx, cfg.RedisSessionsAddr, cfg.RedisSessionsPassword)
	if err != nil {
		return fmt.Errorf("connect sessions redis: %w", err)
	}
	defer func() { _ = sdb.Close() }()
	sessionStore := session.New(sdb)

	uri := cfg.RabbitMQ.URI()
	publisher := mq.NewPublisher(logger, uri)
	defer publisher.Close()

	router := chi.NewRouter()
	router.Use(httpserver.Middleware(logger)...)
	api.HandlerFromMux(handler.NewServer(st, auditStore, logger), router)

	srv := httpserver.New(httpserver.Options{
		Addr:    ":" + cfg.Port,
		Ready:   readyCheck(db, rdb, sdb),
		Metrics: promhttp.HandlerFor(promreg.New(), promhttp.HandlerOpts{}),
		API:     router,
		Logger:  logger,
	})

	logger.Info("starting server", zap.String("port", cfg.Port))

	// Consume reconnects on its own, so a broker outage never stops the HTTP server.
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		mq.Consume(gctx, logger, uri, messages.ExchangeCreateUserCommand, cfg.Workload,
			func(ctx context.Context, _ string, body []byte) error {
				return handleCreateUser(ctx, logger, st, auditStore, sessionStore, publisher, cfg.Workload, body)
			})
		return nil
	})
	g.Go(func() error { return srv.Run(gctx) })
	if err := g.Wait(); err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

func openRedis(ctx context.Context, addr, password string) (*redis.Client, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	rdb := redis.NewClient(&redis.Options{Addr: addr, Password: password})
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("ping %s: %w", addr, err)
	}
	return rdb, nil
}

func readyCheck(db *sql.DB, rdb, sdb *redis.Client) func(context.Context) error {
	return func(ctx context.Context) error {
		if err := db.PingContext(ctx); err != nil {
			return fmt.Errorf("ping database: %w", err)
		}
		if err := rdb.Ping(ctx).Err(); err != nil {
			return fmt.Errorf("ping audit redis: %w", err)
		}
		if err := sdb.Ping(ctx).Err(); err != nil {
			return fmt.Errorf("ping sessions redis: %w", err)
		}
		return nil
	}
}

// handleCreateUser returns an error only for mq to log. With autoAck, a failed command is not redelivered.
func handleCreateUser(ctx context.Context, logger *zap.Logger, st *store.Store, auditStore *audit.Store, sessionStore *session.Store, pub *mq.Publisher, workload string, body []byte) error {
	var cmd messages.CreateUserCommand
	if err := json.Unmarshal(body, &cmd); err != nil {
		return fmt.Errorf("unmarshal command: %w", err)
	}
	createdAt, err := time.Parse(time.RFC3339, cmd.Timestamp)
	if err != nil {
		return fmt.Errorf("parse command timestamp %q: %w", cmd.Timestamp, err)
	}

	if err := st.CreateUser(ctx, cmd.UUID, createdAt); err != nil {
		return fmt.Errorf("persist user %s: %w", cmd.UUID, err)
	}
	logger.Info("user created", zap.String("uuid", cmd.UUID))
	publishUserEvent(ctx, logger, pub, messages.RoutingKeyUserCreated, cmd.UUID, cmd.Timestamp)
	recordAndPublishAudit(ctx, logger, auditStore, pub, workload, messages.ActionUserCreated, cmd.UUID)
	if err := sessionStore.Start(ctx, workload, cmd.UUID, createdAt); err != nil {
		logger.Error("start session", zap.String("uuid", cmd.UUID), zap.Error(err))
	}

	count, err := st.CountUsers(ctx)
	if err != nil {
		return fmt.Errorf("count users: %w", err)
	}
	if count > maxUsers {
		deleted, err := st.DeleteOldestUser(ctx)
		if err != nil {
			return fmt.Errorf("evict oldest user: %w", err)
		}
		logger.Info("user evicted", zap.String("uuid", deleted.ID), zap.Int("countBefore", count))
		recordAndPublishAudit(ctx, logger, auditStore, pub, workload, messages.ActionUserDeleted, deleted.ID)
		publishUserEvent(ctx, logger, pub, messages.RoutingKeyUserDeleted, deleted.ID, deleted.CreatedAt.UTC().Format(time.RFC3339))
		if err := sessionStore.End(ctx, deleted.ID, time.Now().UTC()); err != nil {
			logger.Error("end session", zap.String("uuid", deleted.ID), zap.Error(err))
		}
	}

	if active, err := sessionStore.ActiveCount(ctx); err != nil {
		logger.Error("count active sessions", zap.Error(err))
	} else {
		logger.Info("active sessions", zap.Int64("count", active))
	}
	return nil
}

// publishUserEvent only logs a failure, because the user is already stored.
func publishUserEvent(ctx context.Context, logger *zap.Logger, pub *mq.Publisher, routingKey, uuid, timestamp string) {
	body, err := json.Marshal(messages.UserEvent{UUID: uuid, Timestamp: timestamp})
	if err != nil {
		logger.Error("marshal user event", zap.String("routingKey", routingKey), zap.Error(err))
		return
	}
	if err := pub.Publish(ctx, messages.ExchangeUserEvents, routingKey, body); err != nil {
		logger.Error("publish user event", zap.String("routingKey", routingKey), zap.Error(err))
	}
}

// recordAndPublishAudit writes the entry to the audit Redis and the fanout exchange. It only logs a
// failure, because the user is already stored.
func recordAndPublishAudit(ctx context.Context, logger *zap.Logger, auditStore *audit.Store, pub *mq.Publisher, workload, action, uuid string) {
	entry := messages.AuditLog{
		Service:   workload,
		Action:    action,
		UUID:      uuid,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}
	if err := auditStore.Record(ctx, entry); err != nil {
		logger.Error("record audit log", zap.String("action", action), zap.Error(err))
	}
	body, err := json.Marshal(entry)
	if err != nil {
		logger.Error("marshal audit log", zap.String("action", action), zap.Error(err))
		return
	}
	if err := pub.Publish(ctx, messages.ExchangeUserAuditLogger, "", body); err != nil {
		logger.Error("publish audit log", zap.String("action", action), zap.Error(err))
	}
}
