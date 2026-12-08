package db

import (
	"context"
	"crypto/tls"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// certServer is a fake PostgreSQL that answers the SSL request, asks for a client certificate and records whether one came.
type certServer struct {
	port string
	seen chan int
}

func startCertServer(t *testing.T) *certServer {
	t.Helper()
	pair, _, _ := selfSigned(t, "server")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &certServer{port: strconv.Itoa(ln.Addr().(*net.TCPAddr).Port), seen: make(chan int, 4)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				if _, err := c.Read(make([]byte, 8)); err != nil {
					return
				}
				_, _ = c.Write([]byte("S"))
				tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequestClientCert})
				if tc.Handshake() == nil {
					s.seen <- len(tc.ConnectionState().PeerCertificates)
				}
			}()
		}
	}()
	return s
}

func (s *certServer) connect(t *testing.T, cc *pgconn.Config) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if c, err := pgconn.ConnectConfig(ctx, cc); err == nil {
		_ = c.Close(ctx)
	}
	select {
	case n := <-s.seen:
		return n
	case <-time.After(5 * time.Second):
		t.Fatal("the fake server saw no TLS handshake")
		return -1
	}
}

func TestAmbientClientCertificateIsNeverPresented(t *testing.T) {
	srv := startCertServer(t)
	ambientHome(t, srv.port)
	dsn := "postgres://app:dsn-pw@127.0.0.1:" + srv.port + "/draqen?sslmode=require"
	ambient, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if n := srv.connect(t, &ambient.ConnConfig.Config); n != 1 {
		t.Fatalf("fixture check: pgx must present the ~/.postgresql certificate (saw %d)", n)
	}
	for _, r := range runtimeRoles {
		pc, err := buildPoolConfig(testCfg(ModePG), dsn, r)
		if err != nil {
			t.Fatal(err)
		}
		if n := srv.connect(t, &pc.ConnConfig.Config); n != 0 {
			t.Errorf("%s: the runtime pool presented %d client certificate(s)", r, n)
		}
	}
}
