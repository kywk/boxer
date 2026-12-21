package main

import (
	"context"
	"database/sql"
	_ "embed"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/boxer/server/kongadmin"
	_ "github.com/lib/pq"
)

//go:embed 001.sql
var migration string

type server struct {
	db      *sql.DB
	dev     bool
	gateway string
	apply   func(context.Context, kongadmin.Input) (kongadmin.Result, error)
}

func (s *server) migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(20261213)"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, migration); err != nil {
		return err
	}
	if s.dev {
		_, err = tx.ExecContext(ctx, `WITH seeded AS (INSERT INTO workspaces VALUES ('demo','Demo') ON CONFLICT DO NOTHING RETURNING id)
 INSERT INTO memberships SELECT id,'local:demo','Publisher' FROM seeded`)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func main() {
	addr := os.Getenv("BOXER_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		log.Fatal("BOXER_ADDR must use a loopback IP")
	}
	dsn := os.Getenv("BOXER_DATABASE_URL")
	if dsn == "" {
		log.Fatal("BOXER_DATABASE_URL is required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	gateway := strings.TrimRight(os.Getenv("BOXER_GATEWAY_URL"), "/")
	if gateway == "" {
		gateway = "http://gateway"
		if os.Setenv("BOXER_GATEWAY_URL", gateway) != nil {
			log.Fatal("cannot set gateway")
		}
	}
	u, err := url.Parse(gateway)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		log.Fatal("invalid BOXER_GATEWAY_URL")
	}
	s := server{db, os.Getenv("BOXER_DEV") == "1", gateway, kongadmin.Apply}
	ctx := context.Background()
	if s.migrate(ctx) != nil {
		log.Fatal("database migration failed")
	}
	handler, err := s.management(&http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	})
	if err != nil {
		log.Fatal(err)
	}
	handler, err = withEditor(handler, os.Getenv("BOXER_WEB_ROOT"))
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal("cannot bind BOXER_ADDR")
	}
	go s.work(ctx)
	go s.managedLoop(ctx)
	srv := http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(srv.Serve(listener))
}
