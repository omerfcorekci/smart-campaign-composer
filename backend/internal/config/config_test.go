package config

import (
	"strings"
	"testing"
)

func TestGetenv(t *testing.T) {
	t.Setenv("SET", "value")
	t.Setenv("EMPTY", "") // what Compose passes on for a variable without a value
	for key, want := range map[string]string{"SET": "value", "EMPTY": "fallback", "UNSET_IN_THIS_TEST": "fallback"} {
		if got := Getenv(key, "fallback"); got != want {
			t.Errorf("Getenv(%s) = %q, want %q", key, got, want)
		}
	}
}

func TestRequire(t *testing.T) {
	t.Setenv("SET", "value")
	t.Setenv("EMPTY", "")
	if got, err := Require("SET"); err != nil || got != "value" {
		t.Errorf("got %q, err = %v", got, err)
	}
	if _, err := Require("EMPTY"); err == nil || !strings.Contains(err.Error(), "EMPTY") {
		t.Errorf("err = %v, want one that names the variable", err)
	}
}
