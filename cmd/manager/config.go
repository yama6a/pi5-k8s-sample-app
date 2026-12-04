package main

import (
	"flag"
	"net"
	"net/url"
	"os"

	"github.com/yama6a/cluster-sampleapp/internal/config"
)

type managerConfig struct {
	config.Common
	Port                  string
	PGHost                string
	PGPort                string
	PGUser                string
	PGPassword            string
	PGDatabase            string
	RedisAddr             string
	RedisPassword         string
	RedisSessionsAddr     string
	RedisSessionsPassword string
}

// The defaults address the in-cluster Services. Redis has no password in-cluster, because a
// CiliumNetworkPolicy admits only the manager.
func parseConfig(args []string) (managerConfig, error) {
	var c managerConfig
	fs := flag.NewFlagSet("manager", flag.ContinueOnError)
	c.AddFlags(fs)
	fs.StringVar(&c.Port, "port", "8080", "HTTP listen port")
	fs.StringVar(&c.PGHost, "pg-host", "sample-workload-cluster-rw.sample-workload.svc.cluster.local", "Postgres host")
	fs.StringVar(&c.PGPort, "pg-port", "5432", "Postgres port")
	fs.StringVar(&c.PGUser, "pg-user", "app", "Postgres user")
	fs.StringVar(&c.PGPassword, "pg-password", "", "Postgres password")
	fs.StringVar(&c.PGDatabase, "pg-database", "app", "Postgres database")
	fs.StringVar(&c.RedisAddr, "redis-addr", "sample-user-manager-cache.sample-user-manager.svc.cluster.local:6379", "audit Redis address")
	fs.StringVar(&c.RedisPassword, "redis-password", "", "audit Redis password")
	fs.StringVar(&c.RedisSessionsAddr, "redis-sessions-addr", "sample-user-manager-redis-sessions.sample-user-manager.svc.cluster.local:6379", "sessions Redis address")
	fs.StringVar(&c.RedisSessionsPassword, "redis-sessions-password", "", "sessions Redis password")
	err := config.Parse(fs, args, os.LookupEnv, &c.Common)
	return c, err
}

// dsn escapes URL-special characters in the credentials.
func (c managerConfig) dsn() string {
	u := url.URL{
		Scheme: "postgresql",
		User:   url.UserPassword(c.PGUser, c.PGPassword),
		Host:   net.JoinHostPort(c.PGHost, c.PGPort),
		Path:   "/" + c.PGDatabase,
	}
	return u.String()
}
