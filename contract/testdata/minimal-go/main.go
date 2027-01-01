// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Command minimal is the Go fixture: no more than a Go image needs to
// pass the contract.
//
// Usage:
//
//	minimal serve                   serve the page on 8080 and /healthz on 8081
//	minimal health                  exit 0, printing nothing, when both answer
//	minimal version                 print the version
//	minimal exit AFTER STATUS TEXT  write TEXT to stderr after AFTER, and exit STATUS
//	minimal write FILE TEXT         write TEXT to FILE
//	minimal read FILE               print FILE
//	minimal sleep                   sleep for ten minutes
//	minimal term                    send PID 1 a SIGTERM
//
// serve stops on SIGTERM or SIGINT, as PID 1 must, since the kernel drops
// a signal to PID 1 that it does not handle. The last five are what ci's
// tests do inside a container, which has no shell to do them with.
//
// The environment changes what serve and health do:
//
//   - MINIMAL_ONE_PORT: serve listens on 8080 alone, which answers /ping
//     as well as the page, and health checks those two.
//   - MINIMAL_EXTRA_PORT: serve listens on this port as well, and refuses
//     to start when it is not a port.
//   - MINIMAL_HEALTH_PAGE: the health port serves the page at / too.
//   - MINIMAL_HEALTH: health prints a line and exits 0 when it is
//     "prints", and exits 1 in silence when it is "fails".
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

// page is what GET / answers on the app port.
const page = "minimal"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "minimal:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 1 && args[0] == "serve":
		return serve()
	case len(args) == 1 && args[0] == "health":
		return health()
	case len(args) == 1 && args[0] == "version":
		fmt.Println("minimal 1")
		return nil
	case len(args) == 4 && args[0] == "exit":
		return exit(args[1], args[2], args[3])
	case len(args) == 3 && args[0] == "write":
		return os.WriteFile(args[1], []byte(args[2]), 0o600)
	case len(args) == 2 && args[0] == "read":
		b, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(b)
		return err
	case len(args) == 1 && args[0] == "sleep":
		time.Sleep(10 * time.Minute)
		return nil
	case len(args) == 1 && args[0] == "term":
		return syscall.Kill(1, syscall.SIGTERM)
	}
	return fmt.Errorf("no such command: %q", args)
}

// exit writes text to stderr once after has passed, and exits status.
func exit(after, status, text string) error {
	wait, err := time.ParseDuration(after)
	if err != nil {
		return err
	}
	code, err := strconv.Atoi(status)
	if err != nil {
		return err
	}
	time.Sleep(wait)
	fmt.Fprintln(os.Stderr, text)
	os.Exit(code)
	return nil
}

// only answers path alone, with body, and anything else 404 with nothing.
func only(path, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, body)
	})
}

// oneport is whether the fixture serves on the app port alone.
func oneport() bool { return os.Getenv("MINIMAL_ONE_PORT") != "" }

func serve() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	healthPort := http.NewServeMux()
	healthPort.Handle("/healthz", only("/healthz", "ok"))
	if os.Getenv("MINIMAL_HEALTH_PAGE") != "" {
		healthPort.Handle("/", only("/", page))
	}
	servers := map[string]http.Handler{":8080": only("/", page), ":8081": healthPort}
	if oneport() {
		mux := http.NewServeMux()
		mux.Handle("/ping", only("/ping", "ok"))
		mux.Handle("/", only("/", page))
		servers = map[string]http.Handler{":8080": mux}
	}
	if port := os.Getenv("MINIMAL_EXTRA_PORT"); port != "" {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return fmt.Errorf("MINIMAL_EXTRA_PORT holds '%s', which is not a port", port)
		}
		servers[":"+port] = only("/", page)
	}
	errs := make(chan error, len(servers))
	var running []*http.Server
	for addr, h := range servers {
		s := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
		running = append(running, s)
		go func() {
			if err := s.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				errs <- err
			}
		}()
	}
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, s := range running {
		if err := s.Shutdown(shutdown); err != nil {
			return err
		}
	}
	return nil
}

func health() error {
	switch os.Getenv("MINIMAL_HEALTH") {
	case "prints":
		fmt.Println("all is well")
		return nil
	case "fails":
		os.Exit(1)
	}
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{
		DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
	}}
	urls := []string{"http://127.0.0.1:8081/healthz", "http://127.0.0.1:8080/"}
	if oneport() {
		urls = []string{"http://127.0.0.1:8080/ping", "http://127.0.0.1:8080/"}
	}
	for _, url := range urls {
		resp, err := client.Get(url)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("GET %s: status %d", url, resp.StatusCode)
		}
	}
	return nil
}
