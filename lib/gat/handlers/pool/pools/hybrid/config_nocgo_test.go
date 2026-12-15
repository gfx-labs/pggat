//go:build !cgo

package hybrid

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/caddyserver/caddy/v2"
)

func TestProvisionRejectsClassifyWithoutCGO(t *testing.T) {
	var factory Factory
	if err := json.Unmarshal([]byte(`{"classify":true}`), &factory); err != nil {
		t.Fatal(err)
	}
	err := factory.Provision(caddy.Context{Context: t.Context()})
	if err == nil || !strings.Contains(err.Error(), "CGO") {
		t.Fatalf("expected a CGO requirement, got %v", err)
	}
}
