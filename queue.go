package main

import (
	"errors"
	"fmt"
	"time"
)

type Room struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type DeviceInfo struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model"`
	Rooms []Room `json:"rooms,omitempty"`
}
type Step struct {
	Robot string  `json:"robot"`
	All   bool    `json:"all"`
	Rooms []int64 `json:"rooms,omitempty"`
	Mode  string  `json:"mode"`
}
type snapshot struct {
	Docked, Active, Paused, ErrorFree bool
	Battery                           *int64
}
type record struct {
	Begin, End int64
	Complete   bool
	CleanType  int64
}

func validatePlan(steps []Step, devices map[string]DeviceInfo) error {
	if len(steps) == 0 || len(steps) > 8 {
		return errors.New("plan requires 1–8 steps")
	}
	for i, s := range steps {
		d, ok := devices[s.Robot]
		if !ok {
			return fmt.Errorf("step %d: unknown robot", i+1)
		}
		if s.Mode != "vacuum" && s.Mode != "vacuum_mop" && s.Mode != "mop" {
			return fmt.Errorf("step %d: unsupported mode", i+1)
		}
		if s.All == (len(s.Rooms) > 0) {
			return fmt.Errorf("step %d: choose all or explicit rooms", i+1)
		}
		if len(s.Rooms) > 64 {
			return errors.New("too many rooms")
		}
		known := map[int64]bool{}
		for _, r := range d.Rooms {
			known[r.ID] = true
		}
		seen := map[int64]bool{}
		for _, id := range s.Rooms {
			if id <= 0 || !known[id] || seen[id] {
				return fmt.Errorf("step %d: unknown or duplicate room %d", i+1, id)
			}
			seen[id] = true
		}
	}
	return nil
}
func completed(s snapshot, r record, start time.Time, observedStart, cancelled bool) bool {
	return observedStart && !cancelled && s.Docked && s.ErrorFree && r.Complete && r.Begin >= start.Unix() && r.End >= r.Begin
}

func validateScope(steps []Step, scope map[string][]int64) error {
	if len(scope) == 0 {
		return nil
	}
	for _, step := range steps {
		ids, ok := scope[step.Robot]
		if !ok || step.All || len(step.Rooms) == 0 {
			return errors.New("step is outside allowed room scope; full-map cleaning disabled")
		}
		allowed := map[int64]bool{}
		for _, id := range ids {
			allowed[id] = true
		}
		for _, id := range step.Rooms {
			if !allowed[id] {
				return fmt.Errorf("room %d is outside allowed scope", id)
			}
		}
	}
	return nil
}
