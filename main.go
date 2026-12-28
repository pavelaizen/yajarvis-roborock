package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	r "github.com/portpowered/go-roborock/pkg/roborock"
	"io"
	"os"
	"strings"
	"time"
)

type request struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}
type obj = map[string]any

func props(p obj, req ...string) obj {
	return obj{"type": "object", "properties": p, "required": req, "additionalProperties": false}
}
func tool(name, description string, parameters obj) obj {
	return obj{"type": "function", "name": name, "description": description, "parameters": parameters}
}
func tools() []obj {
	id := obj{"type": "string", "description": "Exact robot ID from roborock_list, never guess."}
	modes := obj{"type": "string", "enum": []string{"vacuum", "vacuum_mop", "mop"}}
	step := props(obj{"robot": id, "mode": modes, "all": obj{"type": "boolean", "description": "True only for a full-map clean"}, "rooms": obj{"type": "array", "items": obj{"type": "integer"}, "description": "Exact active-map IDs from roborock_rooms, omit for full-map cleaning"}}, "robot", "mode", "all")
	return []obj{
		tool("roborock_list", "Discover Roborock vacuums and their names/aliases. Use this before deciding which robot is requested. No other smart-home tool should be used for Roborock.", props(obj{})),
		tool("roborock_rooms", "Read current map room IDs and names for a specific robot. Never guess an unnamed room; ask user to configure its alias. Use before submitting room cleaning.", props(obj{"robot": id}, "robot")),
		tool("roborock_status", "Read actual robot dock/cleaning/error/battery state.", props(obj{"robot": id}, "robot")),
		tool("roborock_plan", "Queue cleaning steps. Different robots and recognized non-overlapping rooms run concurrently; conflicting or ambiguous rooms, full-map cleaning and same robot run in order. Set sequential=true if the user explicitly says then/after. Returns validating, not completion. Never submit another plan to retry uncertainty.", props(obj{"steps": obj{"type": "array", "minItems": 1, "maxItems": 8, "items": step}, "sequential": obj{"type": "boolean", "description": "True when user explicitly requests a sequence; otherwise automatically parallelize non-overlapping rooms."}}, "steps")),
		tool("roborock_plan_status", "Read queue state and confirmed outcomes; say status exactly, not just 'done'.", props(obj{})),
		tool("roborock_cancel_plan", "Cancel the queued plan and prevent remaining stages; does not physically stop already active robots.", props(obj{})),
		tool("roborock_return_dock", "Returns explicitly selected robot to dock and cancels any pending plan. Use only when user requests stop/return to dock.", props(obj{"robot": id}, "robot")),
	}
}
func prompt(step, kind, label string) obj {
	return obj{"prompt": obj{"step": step, "type": kind, "label": label}}
}
func panel(ctx context.Context, v *vendor, j *jobs, p json.RawMessage) (any, error) {
	var q struct{ Action, Step, Value string }
	if e := json.Unmarshal(p, &q); e != nil {
		return nil, errors.New("invalid panel request")
	}
	switch q.Action {
	case "rename-robot", "manage-rooms":
		if j.busy() {
			return nil, errors.New("Сначала завершите или отмените текущую уборку")
		}
		return v.wizard(ctx, q.Action, q.Step, q.Value)
	case "allow-all-rooms":
		if j.busy() {
			return nil, errors.New("Сначала завершите или отмените текущую уборку")
		}
		switch q.Step {
		case "":
			return selectPrompt("allow-all-confirm", "Разрешить все комнаты на всех пылесосах? Ограничения будут сняты, уборка не начнётся.", []obj{
				{"value": "cancel", "label": "Нет, оставить ограничения"},
				{"value": "confirm", "label": "Да, разрешить все комнаты"},
			})
		case "allow-all-confirm":
			if q.Value == "cancel" {
				return obj{"message": "Ограничения оставлены без изменений."}, nil
			}
			if q.Value != "confirm" {
				return nil, errors.New("Неизвестное действие")
			}
			if err := v.editPreferences(func(p *preferences) error {
				p.Scope = map[string][]int64{}
				p.Denied = nil
				return nil
			}); err != nil {
				return nil, err
			}
			return obj{"message": "Все комнаты разрешены на всех пылесосах. Уборка не запущена."}, nil
		default:
			return nil, errors.New("Некорректный шаг")
		}
	case "preferences-status":
		return obj{"message": v.preferencesStatus()}, nil
	case "login":
		if j.busy() {
			return nil, errors.New("cancel cleaning plan before signing in")
		}
		switch q.Step {
		case "":
			if _, e := v.account(); e == nil {
				return selectPrompt("account-menu", "Аккаунт Roborock подключён", []obj{
					{"value": "check", "label": "Проверить подключение"},
					{"value": "disconnect", "label": "Отключить аккаунт"},
					{"value": "close", "label": "Закрыть"},
				})
			}
			return prompt("email", "text", "Roborock account email"), nil
		case "account-menu":
			switch q.Value {
			case "check":
				devices, e := v.discover(ctx)
				if e != nil {
					return obj{"message": "Данные входа сохранены, но Roborock сейчас недоступен."}, nil
				}
				return obj{"message": accountStatusText(devices)}, nil
			case "disconnect":
				return selectPrompt("disconnect-confirm", "Отключить Roborock от этой колонки? Карты и имена сохранятся.", []obj{
					{"value": "cancel", "label": "Нет, оставить подключение"},
					{"value": "confirm", "label": "Да, отключить аккаунт"},
				})
			case "close":
				return obj{"message": "Аккаунт оставлен подключённым."}, nil
			}
		case "disconnect-confirm":
			if q.Value == "cancel" {
				return obj{"message": "Аккаунт оставлен подключённым."}, nil
			}
			if q.Value != "confirm" {
				return nil, errors.New("Неизвестное действие")
			}
			if e := v.disconnectAccount(); e != nil {
				return nil, e
			}
			return obj{"message": "Аккаунт отключён от колонки. Настройки комнат сохранены. Для нового входа откройте «Аккаунт Roborock»."}, nil
		case "email":
			if _, e := v.account(); e == nil {
				return nil, errors.New("Аккаунт уже подключён; отключите его перед новым входом")
			}
			if e := v.requestCode(ctx, strings.TrimSpace(q.Value)); e != nil {
				return nil, e
			}
			return obj{"message": "Roborock sent a verification code", "prompt": obj{"step": "code", "type": "password", "label": "Email verification code"}}, nil
		case "code":
			if _, e := v.account(); e == nil {
				return nil, errors.New("Аккаунт уже подключён")
			}
			if e := v.loginCode(ctx, strings.TrimSpace(q.Value)); e != nil {
				return nil, e
			}
			return obj{"message": "Signed in. Use Discover robots to verify your account."}, nil
		}
	case "account-status":
		if _, e := v.account(); e != nil {
			return obj{"message": "Аккаунт пока не подключён. Используйте кнопку подключения."}, nil
		}
		devices, e := v.discover(ctx)
		if e != nil {
			return obj{"message": "Авторизация сохранена, но Roborock сейчас недоступен. Попробуйте проверить позже."}, nil
		}
		return obj{"message": accountStatusText(devices)}, nil
	case "discover":
		devices, e := v.discover(ctx)
		if e != nil {
			return nil, e
		}
		msg := []string{}
		for _, d := range devices {
			msg = append(msg, fmt.Sprintf("%s (%s)", d.Name, d.Model))
		}
		if len(msg) == 0 {
			return obj{"message": "Совместимые роботы Roborock не найдены"}, nil
		}
		result := strings.Join(msg, "; ")
		if len([]rune(result)) > 450 {
			result = string([]rune(result)[:450]) + "…"
		}
		return obj{"message": result}, nil
	case "inspect-status", "inspect-rooms":
		if q.Step == "" {
			devices, e := v.discover(ctx)
			if e != nil {
				return nil, e
			}
			options := []obj{}
			for _, d := range devices {
				options = append(options, obj{"value": d.ID, "label": d.Name + " (" + d.Model + ")"})
			}
			if len(options) == 0 {
				return obj{"message": "Пылесосы не найдены"}, nil
			}
			return obj{"prompt": obj{"step": "robot", "type": "select", "label": "Выберите пылесос", "options": options}}, nil
		}
		if q.Step != "robot" {
			return nil, errors.New("invalid robot selection")
		}
		if q.Action == "inspect-rooms" {
			info, e := v.rooms(ctx, q.Value)
			if e != nil {
				return nil, e
			}
			return obj{"message": roomText(info)}, nil
		}
		session, e := v.open(ctx, q.Value)
		if e != nil {
			return nil, e
		}
		defer session.Close()
		snap, st, e := getSnap(ctx, session)
		if e != nil {
			return nil, e
		}
		battery := "unknown"
		if st.Battery != nil {
			battery = fmt.Sprint(*st.Battery)
		}
		return obj{"message": fmt.Sprintf("Docked: %t; Active: %t; Error-free: %t; Battery: %s%%", snap.Docked, snap.Active, snap.ErrorFree, battery)}, nil
	case "plan-status":
		s := j.status()
		return obj{"message": fmt.Sprintf("%s: %s (%d/%d)", s.Status, s.Message, s.Step, s.Total)}, nil
	}
	return nil, errors.New("unknown panel action")
}
func callTool(ctx context.Context, v *vendor, j *jobs, p json.RawMessage) (any, error) {
	var q struct {
		Name      string
		Arguments json.RawMessage
	}
	if e := json.Unmarshal(p, &q); e != nil {
		return nil, errors.New("invalid request")
	}
	var a struct {
		Robot      string
		Steps      []Step
		Sequential bool
	}
	if len(q.Arguments) != 0 {
		if e := json.Unmarshal(q.Arguments, &a); e != nil {
			return nil, errors.New("invalid tool arguments")
		}
	}
	switch q.Name {
	case "roborock_list":
		return v.discover(ctx)
	case "roborock_rooms":
		return v.rooms(ctx, a.Robot)
	case "roborock_status":
		s, e := v.open(ctx, a.Robot)
		if e != nil {
			return nil, e
		}
		defer s.Close()
		snap, st, e := getSnap(ctx, s)
		if e != nil {
			return nil, e
		}
		return obj{"robot": a.Robot, "docked": snap.Docked, "active": snap.Active, "paused": snap.Paused, "error_free": snap.ErrorFree, "battery": st.Battery, "state": st.State}, nil
	case "roborock_plan":
		if !v.cleaningEnabled() {
			return nil, errors.New("Управление уборкой выключено. Включите его в настройках плагина.")
		}
		return j.start(a.Steps, a.Sequential)
	case "roborock_plan_status":
		return j.status(), nil
	case "roborock_cancel_plan":
		return j.stop(), nil
	case "roborock_return_dock":
		if !v.cleaningEnabled() {
			return nil, errors.New("Cleaning control disabled in settings.")
		}
		s, e := v.open(ctx, a.Robot)
		if e != nil {
			return nil, e
		}
		defer s.Close()
		j.stop()
		ack, e := s.ReturnToDock(ctx, r.EmptyRequest{})
		if e != nil || !ack.Acknowledged {
			return nil, errors.New("return command not confirmed; check robot")
		}
		return obj{"status": "return command accepted", "note": "Check actual status before claiming docked"}, nil
	}
	return nil, errors.New("unknown tool")
}
func serve(in io.Reader, out io.Writer) error {
	b, e := readFrame(in)
	if e != nil {
		return e
	}
	var q request
	if json.Unmarshal(b, &q) != nil || q.Method != "init" {
		return errors.New("expected init")
	}
	var init struct {
		API      int
		Settings map[string]any
	}
	if json.Unmarshal(q.Params, &init) != nil || init.API != 1 {
		return errors.New("unsupported API")
	}
	v, e := loadVendor()
	if e != nil {
		return e
	}
	defer v.client.Close()
	v.configured(init.Settings)
	j := newJobs(v)
	defer j.stop()
	if e = writeFrame(out, obj{"result": obj{"api": 1, "tools": tools()}}); e != nil {
		return e
	}
	for {
		b, e = readFrame(in)
		if e != nil {
			return e
		}
		q = request{}
		if json.Unmarshal(b, &q) != nil {
			return errors.New("invalid RPC")
		}
		if q.Method == "shutdown" {
			return nil
		}
		var result any
		var er error
		timeout := 12 * time.Second
		if q.Method == "panel.action" {
			timeout = 18 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		switch q.Method {
		case "configure":
			var cfg map[string]any
			if json.Unmarshal(q.Params, &cfg) != nil {
				er = errors.New("invalid settings")
			} else {
				v.configured(cfg)
				if !v.cleaningEnabled() && j.busy() {
					j.stop()
				}
			}
		case "panel.action":
			result, er = panel(ctx, v, j, q.Params)
			if er != nil {
				result = obj{"message": er.Error()}
				er = nil
			}
		case "tool":
			result, er = callTool(ctx, v, j, q.Params)
		default:
			result = nil
		}
		cancel()
		if er != nil {
			e = writeFrame(out, obj{"error": er.Error()})
		} else {
			e = writeFrame(out, obj{"result": result})
		}
		if e != nil {
			return e
		}
	}
}
func main() {
	if e := serve(os.Stdin, os.Stdout); e != nil && !errors.Is(e, io.EOF) {
		fmt.Fprintln(os.Stderr, "Roborock plugin stopped: protocol or I/O error")
		os.Exit(1)
	}
}

func roomText(info DeviceInfo) string {
	parts := []string{info.Name}
	for _, rm := range info.Rooms {
		parts = append(parts, fmt.Sprintf("%d: %s", rm.ID, rm.Name))
	}
	msg := strings.Join(parts, "; ")
	if len([]rune(msg)) > 480 {
		msg = string([]rune(msg)[:480]) + "…"
	}
	return msg
}

func accountStatusText(devices []DeviceInfo) string {
	return fmt.Sprintf("Подключено к Roborock. Обнаружено роботов: %d. Повторный вход не требуется.", len(devices))
}
