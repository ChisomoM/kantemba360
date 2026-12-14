package config

import (
	"strings"
	"testing"
)

func TestValidateProduction(t *testing.T) {
	base := func() *Config {
		return &Config{
			Env: "production", DBHost: "postgres", DBPort: "5432", DBName: "kantemba360",
			JWTSecret: strings.Repeat("x", 40), SecretsKey: "key",
			PublicBaseURL: "https://shop.example.com", PaymentProvider: "mock",
			MockPaymentSecret: "a-long-random-value", AllowMockPayments: true,
		}
	}
	if err := base().Validate(); err != nil {
		t.Fatalf("good production config refused: %v", err)
	}

	cases := map[string]func(*Config){
		"http public address": func(c *Config) { c.PublicBaseURL = "http://shop.example.com" },
		"mock not allowed":    func(c *Config) { c.AllowMockPayments = false },
		"example mock secret": func(c *Config) { c.MockPaymentSecret = "change-me" },
	}
	for name, change := range cases {
		c := base()
		change(c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}

	dev := base()
	dev.Env = "development"
	dev.PublicBaseURL = "http://localhost:8080"
	dev.AllowMockPayments = false
	dev.MockPaymentSecret = "change-me"
	if err := dev.Validate(); err != nil {
		t.Fatalf("development config refused: %v", err)
	}
}
