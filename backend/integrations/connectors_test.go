package integrations

import (
	"context"
	"testing"
)

// TestAegisBareTokenCredential covers the service-token auth path: a vault
// credential WITHOUT ':' is used directly as the bearer (the EDR issues it
// in its settings); email:password still performs the login round-trip.
func TestAegisBareTokenCredential(t *testing.T) {
	c := &aegisClient{}
	tok, err := c.jwt(context.Background(), "http://127.0.0.1:1", "edr-service-token-abc123")
	if err != nil {
		t.Fatalf("bare token: %v", err)
	}
	if tok != "edr-service-token-abc123" {
		t.Fatalf("token = %q", tok)
	}
	// Cached on the second call.
	tok2, err := c.jwt(context.Background(), "http://127.0.0.1:1", "other")
	if err != nil || tok2 != "edr-service-token-abc123" {
		t.Fatalf("cache: %q %v", tok2, err)
	}
}

func TestAegisEmailPasswordRejectedWithoutColon(t *testing.T) {
	c := &aegisClient{}
	if _, err := c.jwt(context.Background(), "http://127.0.0.1:1", ""); err == nil {
		t.Fatal("empty credential must be rejected")
	}
}
