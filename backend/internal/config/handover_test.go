package config

import (
	"strings"
	"testing"
)

func TestValidateHandoverJWTSecret(t *testing.T) {
	for _, secret := range []string{"", " ", "dev-secret-change-me", "replace-with-random-secret", strings.Repeat("x", 31)} {
		cfg := Config{HandoverDeploymentFile: "handover.json", JWTSecret: secret}
		if err := cfg.ValidateHandover(); err == nil || !strings.Contains(err.Error(), "JWT_SECRET") {
			t.Fatal("enabled handover must reject missing, example or short JWT secret")
		}
	}
	cfg := Config{HandoverDeploymentFile: "handover.json", JWTSecret: "994e23cb18a4875ed0296ac69defdde84e73496c27d0669c48743d19847d1012"}
	if err := cfg.ValidateHandover(); err != nil {
		t.Fatal(err)
	}
	if err := (Config{JWTSecret: "dev-secret-change-me"}).ValidateHandover(); err != nil {
		t.Fatalf("legacy configuration should still be accepted: %v", err)
	}
}
