package main

import (
	"strings"
	"testing"
)

func TestDefaultRoomsPermitAllAndExcludeOnlyChosenRoom(t *testing.T) {
	t.Chdir(t.TempDir())
	v := &vendor{}
	v.configured(map[string]any{"enable_cleaning": false})
	v.configured(map[string]any{"enable_cleaning": true})
	step := func(robot string, room int64) Step { return Step{Robot: robot, Rooms: []int64{room}} }
	for _, s := range []Step{step("black", 1), step("black", 2), step("white", 1), {Robot: "black", All: true}} {
		if err := v.checkScope([]Step{s}); err != nil {
			t.Fatalf("fresh setup rejected %+v: %v", s, err)
		}
	}
	if err := v.editPreferences(func(p *preferences) error { return p.editRoom("black", 1, "deny", "") }); err != nil {
		t.Fatal("must be able to exclude a room directly:", err)
	}
	fresh := &vendor{}
	fresh.configured(map[string]any{"enable_cleaning": true})
	for _, s := range []Step{step("black", 1), {Robot: "black", All: true}} {
		if fresh.checkScope([]Step{s}) == nil {
			t.Fatalf("excluded room escaped restriction %+v", s)
		}
	}
	for _, s := range []Step{step("black", 2), step("white", 1), {Robot: "white", All: true}} {
		if err := fresh.checkScope([]Step{s}); err != nil {
			t.Fatalf("unrelated room blocked %+v: %v", s, err)
		}
	}
	if err := fresh.editPreferences(func(p *preferences) error { return p.editRoom("black", 1, "allow", "") }); err != nil {
		t.Fatal(err)
	}
	if err := fresh.checkScope([]Step{{Robot: "black", All: true}}); err != nil {
		t.Fatal("restoring last excluded room must restore full access", err)
	}
}

func TestFreshRoomOptionsShowAllowed(t *testing.T) {
	info := DeviceInfo{ID: "black", Rooms: []Room{{ID: 1, Name: "Зал"}, {ID: 2, Name: "Кухня"}}}
	opts := roomOptions(info, preferences{})
	for _, o := range opts {
		if !strings.Contains(o["label"].(string), "разрешена") {
			t.Fatalf("room not shown as allowed: %+v", o)
		}
	}
}
