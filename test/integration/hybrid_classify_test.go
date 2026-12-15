//go:build integration && cgo

package integration

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"

	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"gfx.cafe/gfx/pggat/lib/auth/credentials"
	"gfx.cafe/gfx/pggat/lib/bouncer/frontends/v0"
	"gfx.cafe/gfx/pggat/lib/fed"
	"gfx.cafe/gfx/pggat/lib/fed/codecs/netconncodec"
	"gfx.cafe/gfx/pggat/lib/gat/gatcaddyfile"
	"gfx.cafe/gfx/pggat/lib/gat/handlers/pool"
	"gfx.cafe/gfx/pggat/lib/gat/handlers/pool/pools/hybrid"
	"gfx.cafe/gfx/pggat/test/pgtest"
)

// The static pool handler only adds a primary. Parse its pool directive and
// supply both recipes as discovery would, without changing the suite's listeners.
func hybridClient(t *testing.T, directive, replicaAddr string) *pgx.Conn {
	t.Helper()
	ctx := tctx(t)
	d := caddyfile.NewTestDispenser(directive)
	d.Next()    // pool
	d.NextArg() // hybrid
	module, err := gatcaddyfile.UnmarshalModule(d, gatcaddyfile.Pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	factory := module.(*hybrid.Factory)
	factory.Logger = zap.NewNop()
	p := factory.NewPool(ctx).(pool.ReplicaPool)
	t.Cleanup(func() { p.Close(ctx) })
	recipe := func(addr string) *pool.Recipe {
		return &pool.Recipe{Dialer: pool.Dialer{
			Address:     addr,
			SSLMode:     "disable",
			Username:    postgresUser,
			Credentials: credentials.FromString(postgresUser, postgresPassword),
			Database:    database,
		}}
	}
	p.AddRecipe(ctx, "primary", recipe(primaryAddr))
	p.AddReplicaRecipe(ctx, "replica", recipe(replicaAddr))

	cfg, err := pgx.ParseConfig(connURL(primaryAddr))
	if err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	cfg.DialFunc = func(context.Context, string, string) (net.Conn, error) { return client, nil }
	done := make(chan error, 1)
	go func() {
		c := fed.NewConn(netconncodec.NewCodec(server))
		_, _, err := frontends.Accept(c, nil)
		if err == nil {
			err = frontends.Authenticate(ctx, c, nil)
		}
		if err == nil {
			err = p.Serve(ctx, c)
		}
		_ = c.Close(ctx)
		done <- err
	}()
	t.Cleanup(func() {
		_ = client.Close()
		if err := <-done; err != nil && !errors.Is(err, io.EOF) {
			t.Errorf("hybrid server: %v", err)
		}
	})
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(ctx) })
	return conn
}

func TestHybridClassify(t *testing.T) {
	ctx := tctx(t)
	// Both servers accept UPDATE. A misrouted write returns the replica's
	// username instead of getting a 25006 and silently succeeding on retry.
	replica := pgtest.StartT(t, database)
	if err := replica.Exec(ctx, `
		CREATE TABLE users (id int PRIMARY KEY, username varchar(50), email varchar(100));
		INSERT INTO users (id, username) VALUES (1, 'replica_alice'), (2, 'replica_bob');
	`); err != nil {
		t.Fatal(err)
	}

	const enabled = `pool hybrid {
		classify
	}`
	const read = `SELECT username FROM users WHERE id = $1`
	const write = `UPDATE users SET email = email WHERE id = $1 RETURNING username`
	for _, tc := range []struct {
		name, directive, writePrefix string
	}{
		{name: "default", directive: "pool hybrid", writePrefix: "replica_"},
		{name: "enabled", directive: enabled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := hybridClient(t, tc.directive, replica.Addr())
			check := func(want, query string, args ...any) {
				t.Helper()
				var got string
				if err := conn.QueryRow(ctx, query, args...).Scan(&got); err != nil {
					t.Fatalf("%s: %v", query, err)
				}
				if got != want {
					t.Fatalf(
						"%s %v returned %q, want %q",
						query,
						args,
						got,
						want,
					)
				}
			}
			for _, mode := range []pgx.QueryExecMode{pgx.QueryExecModeSimpleProtocol, pgx.QueryExecModeExec} {
				args := []any{mode, 1}
				check(tc.writePrefix+"alice", write, args...)
				check("replica_alice", read, args...)
			}

			// Prepare separately so each execution starts with Bind, not Parse.
			if _, err := conn.Prepare(ctx, "write_user", write); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Prepare(ctx, "read_user", read); err != nil {
				t.Fatal(err)
			}
			for i, name := range []string{"alice", "bob"} {
				check(tc.writePrefix+name, "write_user", i+1)
				check("replica_"+name, "read_user", i+1)
			}

			if _, err := conn.Exec(ctx, "BEGIN READ WRITE"); err != nil {
				t.Fatal(err)
			}
			check(tc.writePrefix+"alice", "write_user", 1)
			check(tc.writePrefix+"alice", "read_user", 1)
			if _, err := conn.Exec(ctx, "ROLLBACK"); err != nil {
				t.Fatal(err)
			}
			check("replica_alice", "read_user", 1)
		})
	}

	t.Run("fallback", func(t *testing.T) {
		// A SELECT can hide a write. The sequence survives the error, proving
		// the replica was tried before the primary returned its seeded post.
		if err := replica.Exec(ctx, `
			CREATE SEQUENCE attempts;
			CREATE FUNCTION reject_read() RETURNS text LANGUAGE plpgsql AS $$
			BEGIN
				PERFORM nextval('attempts');
				RAISE EXCEPTION 'read only' USING ERRCODE = '25006';
			END;
			$$;
			CREATE VIEW posts AS SELECT 1 AS id, reject_read() AS title;
		`); err != nil {
			t.Fatal(err)
		}
		conn := hybridClient(t, enabled, replica.Addr())
		var title string
		const query = `SELECT title FROM posts WHERE id = 1`
		if err := conn.QueryRow(ctx, query, pgx.QueryExecModeSimpleProtocol).Scan(&title); err != nil {
			t.Fatal(err)
		}
		if title != "First Post" {
			t.Fatalf("fallback returned %q, want primary's post", title)
		}
		var called bool
		if err := conn.QueryRow(ctx, "SELECT is_called FROM attempts").Scan(&called); err != nil || !called {
			t.Fatalf("replica attempt: is_called = %v, err = %v", called, err)
		}
	})
}
