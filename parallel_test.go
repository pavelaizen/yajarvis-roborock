package main

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestParallelBatches(t *testing.T) {
	inventory := map[string]DeviceInfo{
		"white": {Rooms: []Room{{ID: 1, Name: "Зал"}, {ID: 2, Name: "Ванная (Bathroom)"}, {ID: 3, Name: "Комната 3 (без названия)"}}},
		"black": {Rooms: []Room{{ID: 19, Name: "Living Room"}, {ID: 18, Name: "Bathroom"}, {ID: 20, Name: "Детская спальня"}}},
	}
	hall := Step{Robot: "white", Rooms: []int64{1}, Mode: "vacuum_mop"}
	bath := Step{Robot: "black", Rooms: []int64{18, 20}, Mode: "vacuum"}
	sameHall := Step{Robot: "black", Rooms: []int64{19}, Mode: "vacuum"}
	sameBath := Step{Robot: "white", Rooms: []int64{2}, Mode: "mop"}
	unnamed := Step{Robot: "white", Rooms: []int64{3}, Mode: "vacuum"}
	full := Step{Robot: "white", All: true, Mode: "vacuum"}
	for _, tc := range []struct {
		name    string
		steps   []Step
		ordered bool
		want    [][]int
	}{
		{"different robots, disjoint rooms", []Step{hall, bath}, false, [][]int{{0, 1}}},
		{"same physical room despite different map ID and language", []Step{hall, sameHall}, false, [][]int{{0}, {1}}},
		{"bathroom aliases with suffix", []Step{sameBath, bath}, false, [][]int{{0}, {1}}},
		{"same robot", []Step{hall, sameBath}, false, [][]int{{0}, {1}}},
		{"full map blocks parallel", []Step{full, bath}, false, [][]int{{0}, {1}}},
		{"unknown room blocks parallel", []Step{unnamed, bath}, false, [][]int{{0}, {1}}},
		{"explicit sequence preserved", []Step{hall, bath}, true, [][]int{{0}, {1}}},
		{"later conflicting step waits", []Step{hall, bath, sameHall}, false, [][]int{{0, 1}, {2}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := planBatches(tc.steps, inventory, tc.ordered); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("batches=%v want %v", got, tc.want)
			}
		})
	}
}

func TestRunBatchesConcurrentAndStopsAfterFailure(t *testing.T) {
	started := make(chan int, 3)
	release := make(chan struct{})
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() {
		done <- runBatches(ctx, [][]int{{0, 1}, {2}}, func(ctx context.Context, i int) error {
			started <- i
			if i == 2 {
				return nil
			}
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
			if i == 1 {
				return errors.New("failed stage")
			}
			return nil
		})
	}()
	for i := 0; i < 2; i++ {
		select {
		case n := <-started:
			if n == 2 {
				t.Fatal("later stage started early")
			}
		case <-ctx.Done():
			t.Fatal("independent stages did not start concurrently")
		}
	}
	close(release)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("failure ignored")
		}
	case <-ctx.Done():
		t.Fatal("execution stuck")
	}
	select {
	case n := <-started:
		t.Fatalf("later stage %d ran after failure", n)
	default:
	}
}

func TestConcurrentPlanReportsEachStep(t *testing.T) {
	t.Chdir(t.TempDir())
	j := &jobs{job: Job{Status: "validating", Total: 2, Steps: []Step{{Robot: "white"}, {Robot: "black"}}}}
	ctx := context.Background()
	if err := j.updateStep(ctx, 1, "running", "white cleaning"); err != nil {
		t.Fatal(err)
	}
	if err := j.updateStep(ctx, 2, "running", "black cleaning"); err != nil {
		t.Fatal(err)
	}
	s := j.status()
	if s.Step != 0 || s.StepStates[0].Status != "running" || s.StepStates[1].Status != "running" {
		t.Fatalf("bad concurrent progress %+v", s)
	}
	if err := j.updateStep(ctx, 2, "complete", "black done"); err != nil {
		t.Fatal(err)
	}
	if err := j.updateStep(ctx, 1, "running", "white still cleaning"); err != nil {
		t.Fatal(err)
	}
	now := j.status()
	if now.Step != 1 || now.StepStates[1].Status != "complete" || s.StepStates[1].Status != "running" {
		t.Fatalf("progress lost or snapshot mutated %+v", now)
	}
}
