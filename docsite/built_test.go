package main

import (
	"os"
	"os/exec"
	"sync"
	"testing"
)

var (
	buildOnce sync.Once
	buildErr  error
	buildOut  []byte
)

// builtSite runs `make build` once per test run when dist/index.html is missing. A fresh checkout
// has no dist, and a plain `go test ./...` there, as dagbump's release check runs it, would fail
// the tests that read the built site. An existing dist is used as it is, so `make test` builds once.
func builtSite(t *testing.T) {
	t.Helper()
	buildOnce.Do(func() {
		if _, err := os.Stat("dist/index.html"); err == nil {
			return
		}
		buildOut, buildErr = exec.Command("make", "build").CombinedOutput()
	})
	if buildErr != nil {
		t.Fatalf("make build: %v\n%s", buildErr, buildOut)
	}
}
