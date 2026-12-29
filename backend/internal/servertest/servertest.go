// Package servertest starts a whole command in a test.
package servertest

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// Start calls run with a free port in HTTP_ADDR and waits until it answers. When
// the test ends, it asks run to stop and checks that it does so without an error.
func Start(t *testing.T, run func(context.Context) error) (url string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	t.Setenv("HTTP_ADDR", address)

	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- run(ctx) }()
	t.Cleanup(func() {
		stop()
		select {
		case err := <-stopped:
			if err != nil {
				t.Errorf("stopped with an error: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Error("did not stop")
		}
	})

	url = "http://" + address
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		select {
		case err := <-stopped:
			stopped <- nil // reported here, not again at the end
			t.Fatalf("did not start: %v", err)
		default:
		}
		if response, err := http.Get(url + "/healthz"); err == nil {
			response.Body.Close()
			return url
		}
	}
	t.Fatal("does not answer")
	return ""
}

// Get returns the status and the body of a page.
func Get(t *testing.T, url string) (int, string) {
	t.Helper()
	response, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(body)
}
