package main

import (
	"strings"
	"testing"
)

func TestInspectText(t *testing.T) {
	text := roomText(DeviceInfo{Name: "Black", Rooms: []Room{{ID: 19, Name: "Living room"}, {ID: 18, Name: "Bathroom"}}})
	if !strings.Contains(text, "19: Living room") || !strings.Contains(text, "18: Bathroom") {
		t.Fatalf("missing room labels: %s", text)
	}
}
