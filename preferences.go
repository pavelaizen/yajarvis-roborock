package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

const preferencesFile = "preferences.json"

type preferences struct {
	Aliases map[string]string            `json:"robot_aliases"`
	Rooms   map[string]map[string]string `json:"room_aliases"`
	Scope   map[string][]int64           `json:"movement_scope"`
	Denied  map[string][]int64           `json:"denied_rooms,omitempty"`
	Invalid bool                         `json:"scope_invalid"`
}

func legacyPreferences(settings map[string]any) preferences {
	p := preferences{Aliases: map[string]string{}, Rooms: map[string]map[string]string{}, Scope: map[string][]int64{}}
	if raw, ok := settings["movement_scope"].(string); ok && strings.TrimSpace(raw) != "" {
		if json.Unmarshal([]byte(raw), &p.Scope) != nil || p.Scope == nil {
			p.Invalid = true
			p.Scope = map[string][]int64{}
		}
	} else if raw, ok := settings["enable_cleaning"].(bool); raw && ok {
		// An enabled existing installation with no legacy fields must never silently lose its scope.
		p.Invalid = true
	}
	if s, ok := settings["robot_aliases"].(string); ok {
		var a map[string]string
		if json.Unmarshal([]byte(s), &a) == nil && a != nil {
			p.Aliases = a
		}
	}
	if s, ok := settings["room_aliases"].(string); ok {
		var a map[string]map[string]string
		if json.Unmarshal([]byte(s), &a) == nil && a != nil {
			p.Rooms = a
		}
	}
	return p
}

func (v *vendor) prefsLocked() preferences {
	return preferences{Aliases: v.aliases, Rooms: v.roomAliases, Scope: v.movementScope, Denied: v.deniedRooms, Invalid: v.scopeInvalid}
}
func (v *vendor) applyPrefsLocked(p preferences) {
	if p.Aliases == nil {
		p.Aliases = map[string]string{}
	}
	if p.Rooms == nil {
		p.Rooms = map[string]map[string]string{}
	}
	if p.Scope == nil {
		p.Scope = map[string][]int64{}
	}
	v.aliases = p.Aliases
	v.roomAliases = p.Rooms
	v.movementScope = p.Scope
	v.deniedRooms = p.Denied
	v.scopeInvalid = p.Invalid
}
func (v *vendor) loadPreferencesLocked(settings map[string]any) {
	if v.prefsLoaded {
		return
	}
	v.prefsLoaded = true
	b, e := os.ReadFile(preferencesFile)
	p := preferences{}
	if e == nil {
		if json.Unmarshal(b, &p) != nil || p.Scope == nil || p.Aliases == nil || p.Rooms == nil {
			v.applyPrefsLocked(preferences{Invalid: true})
			return
		}
	} else if os.IsNotExist(e) {
		p = legacyPreferences(settings)
		if savePrivate(preferencesFile, p) != nil {
			p.Invalid = true
		}
	} else {
		p.Invalid = true
	}
	v.applyPrefsLocked(p)
}

func (v *vendor) editPreferences(edit func(*preferences) error) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.scopeInvalid {
		return errors.New("Настройки доступа повреждены; управление заблокировано")
	}
	// Deep copy so a failed save cannot change active permissions.
	b, e := json.Marshal(v.prefsLocked())
	if e != nil {
		return e
	}
	var p preferences
	if e = json.Unmarshal(b, &p); e != nil {
		return e
	}
	if e = edit(&p); e != nil {
		return e
	}
	if e = savePrivate(preferencesFile, p); e != nil {
		return errors.New("Не удалось сохранить настройки")
	}
	v.applyPrefsLocked(p)
	return nil
}

func validAlias(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > 80 {
		return "", errors.New("Введите имя от 1 до 80 символов")
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", errors.New("Недопустимый символ в имени")
		}
	}
	return value, nil
}
func (p *preferences) editRoom(robot string, id int64, action, value string) error {
	if robot == "" || id <= 0 {
		return errors.New("Некорректная комната")
	}
	switch action {
	case "rename":
		label, e := validAlias(value)
		if e != nil {
			return e
		}
		if p.Rooms == nil {
			p.Rooms = map[string]map[string]string{}
		}
		if p.Rooms[robot] == nil {
			p.Rooms[robot] = map[string]string{}
		}
		p.Rooms[robot][fmt.Sprint(id)] = label
	case "allow":
		if len(p.Scope) == 0 {
			ids := p.Denied[robot]
			out := make([]int64, 0, len(ids))
			for _, x := range ids {
				if x != id {
					out = append(out, x)
				}
			}
			if len(out) == 0 {
				delete(p.Denied, robot)
			} else {
				p.Denied[robot] = out
			}
			return nil
		}
		for _, x := range p.Scope[robot] {
			if x == id {
				return nil
			}
		}
		p.Scope[robot] = append(p.Scope[robot], id)
	case "deny":
		if len(p.Scope) == 0 {
			if p.Denied == nil {
				p.Denied = map[string][]int64{}
			}
			for _, x := range p.Denied[robot] {
				if x == id {
					return nil
				}
			}
			p.Denied[robot] = append(p.Denied[robot], id)
			return nil
		}
		ids := p.Scope[robot]
		out := make([]int64, 0, len(ids))
		for _, x := range ids {
			if x != id {
				out = append(out, x)
			}
		}
		p.Scope[robot] = out // Keep an empty robot entry; never fall back to unrestricted mode.
	default:
		return errors.New("Неизвестное действие")
	}
	return nil
}
