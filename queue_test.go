package main

import (
	"bytes"
	"testing"
	"time"
)

func TestValidatePlan(t *testing.T) {
	d := map[string]DeviceInfo{"black": {ID: "black", Rooms: []Room{{ID: 18}, {ID: 19}}}, "white": {ID: "white", Rooms: []Room{{ID: 1}}}}
	good := []Step{{Robot: "black", Rooms: []int64{18, 19}, Mode: "vacuum"}, {Robot: "white", All: true, Mode: "vacuum_mop"}}
	if err := validatePlan(good, d); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]Step{nil, {{Robot: "black", Mode: "vacuum"}}, {{Robot: "black", Rooms: []int64{999}, Mode: "vacuum"}}, {{Robot: "black", All: true, Rooms: []int64{18}, Mode: "vacuum"}}, {{Robot: "black", Rooms: []int64{18, 18}, Mode: "vacuum"}}, {{Robot: "unknown", All: true, Mode: "vacuum"}}, {{Robot: "white", All: true, Mode: "unknown"}}} {
		if validatePlan(bad, d) == nil {
			t.Fatalf("accepted invalid plan %+v", bad)
		}
	}
}
func TestCompletionGate(t *testing.T) {
	start := time.Unix(1000, 0)
	r := record{Begin: 1001, End: 1030, Complete: true, CleanType: 3}
	s := snapshot{Docked: true, ErrorFree: true}
	if !completed(s, r, start, false, false) { /* seen-start mandatory below */
	} else {
		t.Fatal("accepted unseen start")
	}
	if !completed(s, r, start, true, false) {
		t.Fatal("valid record rejected")
	}
	if completed(s, r, start, true, true) {
		t.Fatal("cancelled advanced")
	}
	stale := r
	stale.Begin = 999
	if completed(s, stale, start, true, false) {
		t.Fatal("stale record accepted")
	}
	failed := r
	failed.Complete = false
	if completed(s, failed, start, true, false) {
		t.Fatal("failed record accepted")
	}
	s.Docked = false
	if completed(s, r, start, true, false) {
		t.Fatal("not docked advanced")
	}
}
func TestFraming(t *testing.T) {
	var b bytes.Buffer
	if err := writeFrame(&b, map[string]any{"method": "init"}); err != nil {
		t.Fatal(err)
	}
	p, err := readFrame(&b)
	if err != nil || string(p) != "{\"method\":\"init\"}" {
		t.Fatalf("frame %s %v", p, err)
	}
	if _, err := readFrame(bytes.NewReader([]byte{0, 0, 0, 0})); err == nil {
		t.Fatal("accepted empty frame")
	}
}
