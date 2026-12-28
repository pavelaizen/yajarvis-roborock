package main

import "testing"

func TestHallScope(t *testing.T) {
	scope := map[string][]int64{"black": {19}, "white": {3}}
	if e := validateScope([]Step{{Robot: "black", Rooms: []int64{19}}, {Robot: "white", Rooms: []int64{3}}}, scope); e != nil {
		t.Fatal(e)
	}
	for _, s := range []Step{{Robot: "black", Rooms: []int64{16}}, {Robot: "white", All: true}, {Robot: "white", Rooms: []int64{3, 5}}, {Robot: "other", Rooms: []int64{19}}} {
		if validateScope([]Step{s}, scope) == nil {
			t.Fatalf("scope allowed %+v", s)
		}
	}
}
