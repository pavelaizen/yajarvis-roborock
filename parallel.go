package main

import (
	"context"
	"fmt"
	"strings"
	"unicode"
)

// IDs are local to each map. Recognize common room labels across languages,
// conservatively treating all bedrooms and bathrooms as potentially shared.
// Unnamed, custom/ambiguous or whole-map targets never run alongside other robots.
func roomClasses(name string) map[string]bool {
	n := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "ё", "е")
	if n == "" || strings.Contains(n, "без названия") || strings.Contains(n, "unnamed") {
		return nil
	}
	words := strings.FieldsFunc(n, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	classes := map[string]bool{}
	for _, w := range words {
		switch {
		case w == "зал" || w == "hall" || w == "hallway" || w == "living" || w == "lounge" || w == "salon" || strings.HasPrefix(w, "гостин") || strings.HasPrefix(w, "коридор") || w == "corridor" || strings.HasPrefix(w, "прихож"):
			classes["living-hall"] = true
		case strings.HasPrefix(w, "ванн") || strings.HasPrefix(w, "туалет") || strings.HasPrefix(w, "сануз") || strings.HasPrefix(w, "bathroom") || w == "bath" || w == "toilet" || w == "wc":
			classes["bathroom"] = true
		case strings.HasPrefix(w, "спаль") || strings.HasPrefix(w, "детск") || strings.HasPrefix(w, "bedroom") || w == "nursery":
			classes["bedroom"] = true
		case strings.HasPrefix(w, "кух") || strings.HasPrefix(w, "kitchen"):
			classes["kitchen"] = true
		case strings.HasPrefix(w, "балкон") || strings.HasPrefix(w, "террас") || w == "balcony" || w == "terrace":
			classes["balcony"] = true
		case strings.HasPrefix(w, "кабинет") || w == "office" || w == "study":
			classes["office"] = true
		case strings.HasPrefix(w, "гардероб") || w == "wardrobe" || w == "closet":
			classes["closet"] = true
		}
	}
	return classes
}

func stepClasses(s Step, inventory map[string]DeviceInfo) map[string]bool {
	if s.All || len(s.Rooms) == 0 {
		return nil
	}
	labels := map[int64]string{}
	for _, r := range inventory[s.Robot].Rooms {
		labels[r.ID] = r.Name
	}
	out := map[string]bool{}
	for _, id := range s.Rooms {
		c := roomClasses(labels[id])
		if len(c) == 0 {
			return nil
		}
		for k := range c {
			out[k] = true
		}
	}
	return out
}

func planBatches(steps []Step, inventory map[string]DeviceInfo, ordered bool) [][]int {
	var out [][]int
	robots := map[string]bool{}
	rooms := map[string]bool{}
	unknown := false
	for i, s := range steps {
		keys := stepClasses(s, inventory)
		conflict := ordered || unknown || len(keys) == 0 || robots[s.Robot]
		for k := range keys {
			if rooms[k] {
				conflict = true
			}
		}
		if len(out) == 0 || conflict {
			out = append(out, []int{})
			robots = map[string]bool{}
			rooms = map[string]bool{}
			unknown = false
		}
		out[len(out)-1] = append(out[len(out)-1], i)
		robots[s.Robot] = true
		for k := range keys {
			rooms[k] = true
		}
		unknown = unknown || len(keys) == 0
	}
	return out
}

// Run independent steps concurrently, but wait for every started step to
// finish before processing a subsequent batch. A failure blocks later batches;
// it does not silently abandon monitoring another already-moving robot.
func runBatches(ctx context.Context, batches [][]int, run func(context.Context, int) error) error {
	for _, batch := range batches {
		if err := ctx.Err(); err != nil {
			return err
		}
		type result struct {
			index int
			err   error
		}
		results := make(chan result, len(batch))
		for _, i := range batch {
			go func(i int) {
				if e := ctx.Err(); e != nil {
					results <- result{i, e}
					return
				}
				results <- result{i, run(ctx, i)}
			}(i)
		}
		var first result
		first.index = -1
		for range batch {
			r := <-results
			if r.err != nil && (first.index < 0 || r.index < first.index) {
				first = r
			}
		}
		if first.index >= 0 {
			return fmt.Errorf("step %d: %w; remaining batches not started", first.index+1, first.err)
		}
	}
	return ctx.Err()
}
