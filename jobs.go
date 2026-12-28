package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	r "github.com/portpowered/go-roborock/pkg/roborock"
	"os"
	"strings"
	"sync"
	"time"
)

type StepState struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

type Job struct {
	ID         string      `json:"id"`
	Status     string      `json:"status"`
	Step       int         `json:"step"`
	Total      int         `json:"total"`
	Message    string      `json:"message"`
	Steps      []Step      `json:"steps"`
	Sequential bool        `json:"sequential"`
	StepStates []StepState `json:"step_states,omitempty"`
}
type jobs struct {
	mu     sync.Mutex
	job    Job
	cancel context.CancelFunc
	vendor *vendor
}

func newJobs(v *vendor) *jobs {
	j := &jobs{vendor: v, job: Job{Status: "idle"}}
	if b, e := os.ReadFile("job.json"); e == nil {
		_ = json.Unmarshal(b, &j.job)
	}
	if j.job.Status == "running" || j.job.Status == "validating" || j.job.Status == "cancelling" {
		j.job.Status = "interrupted"
		j.job.Message = "Plugin restarted; no further cleaning steps will start"
		_ = savePrivate("job.json", j.job)
	}
	return j
}
func (j *jobs) status() Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := j.job
	out.StepStates = append([]StepState(nil), out.StepStates...)
	return out
}
func (j *jobs) busy() bool { j.mu.Lock(); defer j.mu.Unlock(); return j.cancel != nil }
func (j *jobs) updateStep(ctx context.Context, step int, status, msg string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	next := j.job
	if step < 1 || step > len(next.Steps) {
		return errors.New("invalid step")
	}
	next.StepStates = append([]StepState(nil), next.StepStates...)
	if len(next.StepStates) != len(next.Steps) {
		next.StepStates = make([]StepState, len(next.Steps))
		for i := range next.StepStates {
			next.StepStates[i].Status = "pending"
		}
	}
	next.StepStates[step-1] = StepState{Status: status, Message: msg}
	next.Status = "running"
	next.Step = 0
	parts := []string{}
	for i, st := range next.StepStates {
		if st.Status == "complete" {
			next.Step++
		}
		if st.Status != "pending" {
			parts = append(parts, fmt.Sprintf("step %d %s: %s", i+1, st.Status, st.Message))
		}
	}
	next.Message = strings.Join(parts, "; ")
	if e := savePrivate("job.json", next); e != nil {
		return errors.New("could not persist cleaning plan")
	}
	j.job = next
	return nil
}
func (j *jobs) start(steps []Step, sequential bool) (Job, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.cancel != nil {
		return Job{}, errors.New("a cleaning plan is already running")
	}
	if e := j.vendor.checkScope(steps); e != nil {
		return Job{}, e
	}
	// All room ids are re-read before movement; preliminary validation is intentionally structural.
	d := map[string]DeviceInfo{}
	for _, s := range steps {
		di := d[s.Robot]
		di.ID = s.Robot
		for _, id := range s.Rooms {
			di.Rooms = append(di.Rooms, Room{ID: id})
		}
		d[s.Robot] = di
	}
	if e := validatePlan(steps, d); e != nil {
		return Job{}, e
	}
	j.vendor.mu.Lock()
	for id := range d {
		if _, ok := j.vendor.devices[id]; !ok {
			j.vendor.mu.Unlock()
			return Job{}, errors.New("discover robots before submitting a plan")
		}
	}
	j.vendor.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	next := Job{ID: fmt.Sprintf("%d", time.Now().UnixNano()), Status: "validating", Total: len(steps), Steps: steps, Sequential: sequential, Message: "Checking every step; no robot has started yet"}
	if e := savePrivate("job.json", next); e != nil {
		cancel()
		return Job{}, errors.New("could not persist cleaning plan")
	}
	j.cancel = cancel
	j.job = next
	go j.run(ctx, steps, sequential)
	return next, nil
}
func (j *jobs) stop() Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.cancel != nil {
		j.cancel()
		j.job.Status = "cancelling"
		j.job.Message = "No further steps will start. To stop physical movement, send the robot to its dock."
		_ = savePrivate("job.json", j.job)
	}
	return j.job
}
func (j *jobs) run(ctx context.Context, steps []Step, sequential bool) {
	err := j.execute(ctx, steps, sequential)
	j.mu.Lock()
	defer j.mu.Unlock()
	if ctx.Err() != nil {
		j.job.Status = "cancelled"
		j.job.Message = "Queue cancelled; no further steps will start."
	} else if err != nil {
		j.job.Status = "failed"
		j.job.Message = err.Error()
	} else {
		j.job.Status = "complete"
		j.job.Message = "All steps verified completed"
	}
	_ = savePrivate("job.json", j.job)
	if j.cancel != nil {
		j.cancel()
	}
	j.cancel = nil
}
func (j *jobs) execute(ctx context.Context, steps []Step, sequential bool) error {
	// Verify all requested rooms before the first command.
	inventory := map[string]DeviceInfo{}
	for _, s := range steps {
		if _, ok := inventory[s.Robot]; ok {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 25*time.Second)
		if s.All {
			inventory[s.Robot] = DeviceInfo{ID: s.Robot}
			cancel()
			continue
		}
		info, e := j.vendor.rooms(c, s.Robot)
		cancel()
		if e != nil {
			return fmt.Errorf("preflight: %s", e)
		}
		inventory[s.Robot] = info
	}
	// A repeated robot may first have an all-room step then a selected step.
	for _, s := range steps {
		if len(s.Rooms) > 0 && len(inventory[s.Robot].Rooms) == 0 {
			c, cancel := context.WithTimeout(ctx, 25*time.Second)
			info, e := j.vendor.rooms(c, s.Robot)
			cancel()
			if e != nil {
				return fmt.Errorf("preflight: %s", e)
			}
			inventory[s.Robot] = info
		}
	}
	if e := validatePlan(steps, inventory); e != nil {
		return e
	}
	batches := planBatches(steps, inventory, sequential)
	return runBatches(ctx, batches, func(ctx context.Context, i int) error {
		s := steps[i]
		if e := j.vendor.checkScope([]Step{s}); e != nil {
			return e
		}
		if e := j.updateStep(ctx, i+1, "running", "Checking robot at dock and mode"); e != nil {
			return e
		}
		if e := j.executeStep(ctx, s, i+1, inventory[s.Robot]); e != nil {
			_ = j.updateStep(ctx, i+1, "failed", e.Error())
			return e
		}
		return j.updateStep(ctx, i+1, "complete", "Successful cleaning record and return to dock verified")
	})
}
func (j *jobs) executeStep(ctx context.Context, step Step, index int, preflight DeviceInfo) error {
	life, end := context.WithTimeout(ctx, 6*time.Hour+2*time.Minute)
	defer end()
	// OpenDevice binds the session lifetime to its opening context.
	// Keep that context for the whole step, but restrict individual RPCs.
	type openResult struct {
		session *r.DeviceSession
		err     error
	}
	ch := make(chan openResult, 1)
	go func() { session, err := j.vendor.open(life, step.Robot); ch <- openResult{session, err} }()
	var s *r.DeviceSession
	var e error
	select {
	case opened := <-ch:
		s, e = opened.session, opened.err
	case <-time.After(15 * time.Second):
		end()
		return errors.New("robot connection timeout")
	case <-ctx.Done():
		return ctx.Err()
	}
	c, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if e != nil {
		return e
	}
	defer s.Close()
	// Do not cancel the session when the initial operation deadline ends.
	if !step.All {
		info, e := j.vendor.sessionRooms(c, step.Robot, s)
		if e != nil {
			return e
		}
		if e = validatePlan([]Step{step}, map[string]DeviceInfo{step.Robot: info}); e != nil {
			return e
		}
		for _, id := range step.Rooms {
			var before, after string
			for _, r := range preflight.Rooms {
				if r.ID == id {
					before = r.Name
				}
			}
			for _, r := range info.Rooms {
				if r.ID == id {
					after = r.Name
				}
			}
			if before == "" || before != after {
				return errors.New("room mapping changed since preflight; no cleaning command sent")
			}
		}

	}
	snap, st, e := getSnap(c, s)
	if e != nil {
		return e
	}
	if !snap.Docked || snap.Active || !snap.ErrorFree {
		return errors.New("robot is not idle and healthy at its dock")
	}
	if e = setMode(c, s, step.Mode, st); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	if e = j.updateStep(ctx, index, "running", "Sending one cleaning command"); e != nil {
		return e
	}
	if e := j.vendor.checkScope([]Step{step}); e != nil {
		return e
	}
	start := time.Now()
	var ack r.CommandAcknowledgement
	if step.All {
		ack, e = s.StartCleaning(c, r.EmptyRequest{})
	} else {
		ack, e = s.CleanSegments(c, r.CleanSegmentsRequest{Segments: step.Rooms, Repeats: 1})
	}
	if e != nil || !ack.Acknowledged {
		return errors.New("start was not confirmed; no automatic retry")
	}
	if e = j.updateStep(ctx, index, "running", "Command accepted; waiting for actual cleaning"); e != nil {
		return e
	}
	cancel()
	deadline := time.Now().Add(6 * time.Hour)
	started := false
	startDeadline := time.Now().Add(120 * time.Second)
	faults := 0
	for time.Now().Before(deadline) {
		if e = waitCtx(ctx, 10*time.Second); e != nil {
			return e
		}
		op, done := context.WithTimeout(ctx, 20*time.Second)
		ss, _, e := getSnap(op, s)
		if e != nil {
			done()
			faults++
			if faults >= 3 {
				return errors.New("robot status unavailable")
			}
			continue
		}
		faults = 0
		if !ss.ErrorFree || ss.Paused {
			done()
			return errors.New("robot reported error or pause")
		}
		if ss.Active && !started {
			started = true
			if e = j.updateStep(ctx, index, "running", "Cleaning observed; waiting for successful return to dock"); e != nil {
				done()
				return e
			}
		}
		if !started && time.Now().After(startDeadline) {
			done()
			return errors.New("robot never confirmed start")
		}
		if started && ss.Docked && !ss.Active {
			rec, re := lastRecord(op, s)
			done()
			expected := int64(r.CleanTypeSelectZone)
			if step.All {
				expected = int64(r.CleanTypeAllZone)
			}
			if re == nil && rec.CleanType == expected && completed(ss, rec, start, started, ctx.Err() != nil) {
				return nil
			}
			if re == nil && rec.Begin >= start.Unix() && !rec.Complete {
				return errors.New("cleaning history reports incomplete")
			}
			// Allow reporting latency, but never treat a docked state as completion alone.
			for n := 0; n < 5; n++ {
				if e = waitCtx(ctx, 10*time.Second); e != nil {
					return e
				}
				op, done := context.WithTimeout(ctx, 20*time.Second)
				fresh, _, se := getSnap(op, s)
				rec, re = lastRecord(op, s)
				done()
				if se == nil && re == nil && rec.CleanType == expected && completed(fresh, rec, start, true, ctx.Err() != nil) {
					return nil
				}
				if se == nil && (!fresh.ErrorFree || fresh.Active || fresh.Paused) {
					return errors.New("unexpected robot state at completion")
				}
			}
			return errors.New("new successful cleaning record not confirmed")
		}
		done()
	}
	return errors.New("cleaning timeout")
}
