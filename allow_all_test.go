package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAllowAllRequiresConfirmationAndPersists(t *testing.T) {
	t.Chdir(t.TempDir())
	v := &vendor{}
	v.configured(map[string]any{"enable_cleaning": true, "movement_scope": "{\"black\":[18],\"white\":[1]}", "robot_aliases": "{\"black\":\"Black\"}", "room_aliases": "{\"black\":{\"18\":\"Bathroom\"}}"})
	run := func(step, value string) string {
		t.Helper()
		raw, _ := json.Marshal(obj{"action": "allow-all-rooms", "step": step, "value": value})
		result, err := panel(context.Background(), v, &jobs{}, raw)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(result)
		return string(b)
	}
	forbidden := []Step{{Robot: "black", Rooms: []int64{20}}}
	if v.checkScope(forbidden) == nil {
		t.Fatal("initial scope not restricted")
	}
	if !strings.Contains(run("", ""), "confirm") {
		t.Fatal("missing confirmation")
	}
	if v.checkScope(forbidden) == nil {
		t.Fatal("opened before confirmation")
	}
	run("allow-all-confirm", "cancel")
	if v.checkScope(forbidden) == nil {
		t.Fatal("cancel opened scope")
	}
	run("allow-all-confirm", "confirm")
	if err := v.checkScope(forbidden); err != nil {
		t.Fatal(err)
	}
	fresh := &vendor{}
	fresh.configured(map[string]any{"enable_cleaning": true})
	if err := fresh.checkScope([]Step{{Robot: "black", All: true}, {Robot: "white", All: true}}); err != nil {
		t.Fatal(err)
	}
	if fresh.aliases["black"] != "Black" || fresh.roomAliases["black"]["18"] != "Bathroom" {
		t.Fatal("aliases lost")
	}
	fresh.configured(map[string]any{"enable_cleaning": false})
	if fresh.checkScope(forbidden) == nil {
		t.Fatal("global movement switch ignored")
	}
}

func TestAllowAllPromptFitsPanelContract(t *testing.T) {
	raw, _ := json.Marshal(obj{"action": "allow-all-rooms"})
	out, err := panel(context.Background(), &vendor{}, &jobs{}, raw)
	if err != nil {
		t.Fatal(err)
	}
	prm := out.(obj)["prompt"].(obj)
	if utf8.RuneCountInString(prm["label"].(string)) > 120 {
		t.Fatal("prompt exceeds host label length")
	}
}
