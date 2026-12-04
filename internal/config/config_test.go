package config_test

import (
	"flag"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zapcore"

	"github.com/yama6a/cluster-sampleapp/internal/config"
)

func parse(t *testing.T, env map[string]string, args ...string) (config.Common, error) {
	t.Helper()

	var c config.Common
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	c.AddFlags(fs)
	lookup := func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}
	return c, config.Parse(fs, args, lookup, &c)
}

func fullEnv() map[string]string {
	return map[string]string{
		"WORKLOAD_NAME":     "sample-user-manager",
		"RABBITMQ_HOST":     "broker",
		"RABBITMQ_PORT":     "5673",
		"RABBITMQ_VHOST":    "apps",
		"RABBITMQ_USERNAME": "user",
		"RABBITMQ_PASSWORD": "p@ss:w/rd",
	}
}

func TestParse(t *testing.T) {
	t.Parallel()

	c, err := parse(t, fullEnv())
	require.NoError(t, err)

	assert.Equal(t, "sample-user-manager", c.Workload)
	assert.Equal(t, zapcore.InfoLevel, c.LogLevel)
	assert.Equal(t, "amqp://user:p%40ss%3Aw%2Frd@broker:5673/apps", c.RabbitMQ.URI())
}

func TestParseFlagBeatsEnv(t *testing.T) {
	t.Parallel()

	env := fullEnv()
	env["LOG_LEVEL"] = "warn"
	c, err := parse(t, env, "-log-level", "debug")
	require.NoError(t, err)

	assert.Equal(t, zapcore.DebugLevel, c.LogLevel)
}

func TestParseNamesEveryMissingVariable(t *testing.T) {
	t.Parallel()

	_, err := parse(t, map[string]string{"RABBITMQ_HOST": "broker"})
	require.EqualError(t, err, "missing required environment variables: "+
		"WORKLOAD_NAME, RABBITMQ_PORT, RABBITMQ_VHOST, RABBITMQ_USERNAME, RABBITMQ_PASSWORD")
}

func TestParseRejectsBadLogLevel(t *testing.T) {
	t.Parallel()

	env := fullEnv()
	env["LOG_LEVEL"] = "loud"
	_, err := parse(t, env)
	require.Error(t, err)
}
