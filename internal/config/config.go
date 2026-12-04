// Package config reads the settings of a binary from environment variables, then from flags. A flag foo-bar
// reads the variable FOO_BAR.
package config

import (
	"flag"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/yama6a/gokit/v2/flagenv"
	"go.uber.org/zap/zapcore"
)

// Common holds the settings all three binaries read. Every one but LogLevel is required.
type Common struct {
	LogLevel zapcore.Level
	Workload string
	RabbitMQ RabbitMQ
}

// RabbitMQ is the broker address and credentials.
type RabbitMQ struct {
	Host     string
	Port     string
	VHost    string
	Username string
	Password string
}

// AddFlags registers the common settings on fs.
func (c *Common) AddFlags(fs *flag.FlagSet) {
	fs.TextVar(&c.LogLevel, "log-level", zapcore.InfoLevel, "debug, info, warn or error")
	fs.StringVar(&c.Workload, "workload-name", "", "the service field of audit messages, and the queue name prefix")
	fs.StringVar(&c.RabbitMQ.Host, "rabbitmq-host", "", "broker host")
	fs.StringVar(&c.RabbitMQ.Port, "rabbitmq-port", "", "broker port")
	fs.StringVar(&c.RabbitMQ.VHost, "rabbitmq-vhost", "", "broker virtual host")
	fs.StringVar(&c.RabbitMQ.Username, "rabbitmq-username", "", "broker user")
	fs.StringVar(&c.RabbitMQ.Password, "rabbitmq-password", "", "broker password")
}

// Parse fills fs from the variables lookup reads, then from args. It fails once and names every required
// common setting that is empty.
func Parse(fs *flag.FlagSet, args []string, lookup func(string) (string, bool), c *Common) error {
	if err := (flagenv.Env{Lookup: lookup}).Parse(fs, args); err != nil {
		return err
	}
	required := []struct{ name, value string }{
		{"WORKLOAD_NAME", c.Workload},
		{"RABBITMQ_HOST", c.RabbitMQ.Host},
		{"RABBITMQ_PORT", c.RabbitMQ.Port},
		{"RABBITMQ_VHOST", c.RabbitMQ.VHost},
		{"RABBITMQ_USERNAME", c.RabbitMQ.Username},
		{"RABBITMQ_PASSWORD", c.RabbitMQ.Password},
	}
	var missing []string
	for _, r := range required {
		if r.value == "" {
			missing = append(missing, r.name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}
	return nil
}

// URI returns the AMQP URI. It escapes URL-special characters in the credentials.
func (r RabbitMQ) URI() string {
	u := url.URL{
		Scheme: "amqp",
		User:   url.UserPassword(r.Username, r.Password),
		Host:   net.JoinHostPort(r.Host, r.Port),
		Path:   "/" + r.VHost,
	}
	return u.String()
}
