package main

import (
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// freeAddr is a loopback address nothing listens on yet.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

// BadgARR starts with its settings from the environment, answers its
// health check, runs the Silo proxy when Silo's address is set, and stops
// cleanly on SIGTERM (docker stop).
func TestRunServesAndStops(t *testing.T) {
	listen, proxy := freeAddr(t), freeAddr(t)
	t.Setenv("BADGARR_DATA", t.TempDir())
	t.Setenv("BADGARR_LISTEN", listen)
	t.Setenv("BADGARR_BASE_URL", "http://"+listen)
	t.Setenv("BADGARR_SILO_URL", "http://127.0.0.1:"+strings.Split(proxy, ":")[1])
	t.Setenv("BADGARR_SILO_PROXY_LISTEN", proxy)
	errc := make(chan error, 1)
	go func() { errc <- run() }()
	up := false
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if resp, err := http.Get("http://" + listen + "/healthz"); err == nil {
			resp.Body.Close()
			up = resp.StatusCode == 200
			break
		}
	}
	if !up {
		t.Fatal("BadgARR did not start")
	}
	if healthcheck() != 0 {
		t.Error("the health check failed while running")
	}
	if resp, err := http.Get("http://" + proxy + "/__badgarr/silo-rating-icons.js"); err != nil {
		t.Errorf("the Silo proxy does not answer: %v", err)
	} else {
		resp.Body.Close()
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-errc:
		if err != nil {
			t.Errorf("stopped with %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("BadgARR did not stop")
	}
	if healthcheck() != 1 {
		t.Error("the health check passed after stopping")
	}
	// Settings that do not read stop it before it starts.
	t.Setenv("BADGARR_BASE_URL", "not an address")
	if err := run(); err == nil {
		t.Error("a bad BADGARR_BASE_URL was accepted")
	}
}

// "badgarr version" prints the version.
func TestMainVersion(t *testing.T) {
	old := os.Args
	defer func() { os.Args = old }()
	os.Args = []string{"badgarr", "version"}
	main()
}
