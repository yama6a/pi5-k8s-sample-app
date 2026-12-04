// Command signup is the sample-user-signup binary: it publishes a create-user-command on a fixed
// interval and logs the users.created events and audit messages the manager emits.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/yama6a/gokit/v2/zapx"
	"go.uber.org/zap"

	"github.com/yama6a/cluster-sampleapp/internal/config"
	"github.com/yama6a/cluster-sampleapp/internal/messages"
	"github.com/yama6a/cluster-sampleapp/internal/mq"
)

const publishInterval = 10 * time.Second

func main() {
	var cfg config.Common
	fs := flag.NewFlagSet("signup", flag.ContinueOnError)
	cfg.AddFlags(fs)
	if err := config.Parse(fs, os.Args[1:], os.LookupEnv, &cfg); err != nil {
		fmt.Fprintln(os.Stderr, "signup:", err)
		os.Exit(1)
	}
	logger := zapx.New(zapx.Options{Level: cfg.LogLevel})
	defer func() { _ = logger.Sync() }()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	workload := cfg.Workload
	uri := cfg.RabbitMQ.URI()

	publisher := mq.NewPublisher(logger, uri)
	defer publisher.Close()

	logger.Info("signup started", zap.String("workload", workload))

	var wg sync.WaitGroup
	wg.Go(func() { signupLoop(ctx, logger, publisher) })

	// The queue binds only users.created, so users.deleted never arrives here.
	wg.Go(func() {
		queue := messages.SubscriptionQueue(workload, messages.ExchangeUserEvents)
		mq.Consume(ctx, logger, uri, queue, workload, func(_ context.Context, routingKey string, body []byte) error {
			logger.Info("user event received", zap.String("routingKey", routingKey), zap.ByteString("message", body))
			return nil
		})
	})

	wg.Go(func() {
		queue := messages.SubscriptionQueue(workload, messages.ExchangeUserAuditLogger)
		mq.Consume(ctx, logger, uri, queue, workload, func(_ context.Context, _ string, body []byte) error {
			logger.Info("audit message received", zap.ByteString("message", body))
			return nil
		})
	})

	<-ctx.Done()
	logger.Info("shutting down")
	wg.Wait()
}

func signupLoop(ctx context.Context, logger *zap.Logger, pub *mq.Publisher) {
	ticker := time.NewTicker(publishInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			body, err := json.Marshal(messages.CreateUserCommand{
				UUID:      uuid.NewString(),
				Timestamp: time.Now().UTC().Format(time.RFC3339),
			})
			if err != nil {
				logger.Error("marshal create-user-command", zap.Error(err))
				continue
			}
			// The topology chart binds the command queue with the exchange name as its routing key.
			if err := pub.Publish(ctx, messages.ExchangeCreateUserCommand, messages.ExchangeCreateUserCommand, body); err != nil {
				logger.Error("publish create-user-command", zap.Error(err))
			}
		}
	}
}
