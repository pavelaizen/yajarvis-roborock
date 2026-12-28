package main

import (
	"strings"
	"testing"
)

func TestAccountStatus(t *testing.T) {
	v := []DeviceInfo{{ID: "rr-a", Name: "Black"}, {ID: "rr-b", Name: "White"}}
	s := accountStatusText(v)
	if !strings.Contains(s, "2") || !strings.Contains(s, "Подключено") {
		t.Fatalf("unexpected status %s", s)
	}
}
