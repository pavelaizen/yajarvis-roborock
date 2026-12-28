package main

import (
	"os"
	"testing"
)

func TestLegacySettingsPersistWithoutJSONFields(t *testing.T) {
	t.Chdir(t.TempDir())
	old := &vendor{}
	old.configured(map[string]any{"enable_cleaning": true, "movement_scope": "{\"black\":[18,19],\"white\":[1,3]}", "robot_aliases": "{\"black\":\"Black\"}", "room_aliases": "{\"black\":{\"18\":\"Bathroom\"}}"})
	f, e := os.Stat("preferences.json")
	if e != nil || f.Mode().Perm() != 0600 {
		t.Fatalf("private settings migration missing: %v", e)
	}
	fresh := &vendor{}
	fresh.configured(map[string]any{"enable_cleaning": true})
	if fresh.aliases["black"] != "Black" || fresh.roomAliases["black"]["18"] != "Bathroom" {
		t.Fatal("aliases lost")
	}
	if e := fresh.checkScope([]Step{{Robot: "black", Rooms: []int64{18}}}); e != nil {
		t.Fatal(e)
	}
	if fresh.checkScope([]Step{{Robot: "black", Rooms: []int64{16}}}) == nil || fresh.checkScope([]Step{{Robot: "black", All: true}}) == nil {
		t.Fatal("scope weakened")
	}
}

func TestInvalidLegacyScopeRemainsBlockedAfterRestart(t *testing.T) {
	t.Chdir(t.TempDir())
	v := &vendor{}
	v.configured(map[string]any{"enable_cleaning": true, "movement_scope": "bad"})
	if !v.scopeInvalid {
		t.Fatal("bad scope accepted")
	}
	fresh := &vendor{}
	fresh.configured(map[string]any{"enable_cleaning": true})
	if fresh.checkScope([]Step{{Robot: "black", Rooms: []int64{18}}}) == nil {
		t.Fatal("invalid scope lost at restart")
	}
}

func TestRoomScopeEditNeverWidensWhenLastRoomRemoved(t *testing.T) {
	p := preferences{Scope: map[string][]int64{"black": {18}}}
	if err := p.editRoom("black", 18, "deny", ""); err != nil {
		t.Fatal(err)
	}
	if validateScope([]Step{{Robot: "black", Rooms: []int64{16}}}, p.Scope) == nil || len(p.Scope) == 0 {
		t.Fatal("denying last allowed room unlocked full cleaning")
	}
	if err := p.editRoom("white", 1, "allow", ""); err != nil {
		t.Fatal(err)
	}
	if validateScope([]Step{{Robot: "white", Rooms: []int64{1}}}, p.Scope) != nil {
		t.Fatal("new explicit room not allowed")
	}
	if validateScope([]Step{{Robot: "white", All: true}}, p.Scope) == nil {
		t.Fatal("full cleaning escaped restriction")
	}
}
func TestRoomAliasAndInputValidation(t *testing.T) {
	p := preferences{}
	if err := p.editRoom("robot", 1, "rename", " Ванная "); err != nil {
		t.Fatal(err)
	}
	if p.Rooms["robot"]["1"] != "Ванная" {
		t.Fatal("name not stored")
	}
	if p.editRoom("robot", 1, "rename", "  ") == nil {
		t.Fatal("blank name accepted")
	}
	if p.editRoom("robot", 0, "allow", "") == nil {
		t.Fatal("invalid room accepted")
	}
}
