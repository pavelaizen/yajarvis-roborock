package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var robotIDPattern = regexp.MustCompile("^rr-[0-9a-f]{16}$")

func decodeRoomSelection(value string) (string, int64, error) {
	robot, raw, ok := strings.Cut(value, ":")
	id, e := strconv.ParseInt(raw, 10, 32)
	if !ok || e != nil || id <= 0 || !robotIDPattern.MatchString(robot) {
		return "", 0, errors.New("Некорректный выбор комнаты")
	}
	return robot, id, nil
}
func roomStep(prefix, robot string, id int64) string {
	return fmt.Sprintf("%s-%s-%d", prefix, robot, id)
}
func decodeRoomStep(step string) (string, int64, error) {
	pos := strings.LastIndex(step, "-")
	if len(step) < 4 || pos < 3 {
		return "", 0, errors.New("Некорректный шаг")
	}
	return decodeRoomSelection(step[2:pos] + ":" + step[pos+1:])
}
func selectPrompt(step, label string, options []obj) (obj, error) {
	if len(options) == 0 {
		return nil, errors.New("Ничего не найдено")
	}
	if len(options) > 100 {
		return nil, errors.New("Слишком много вариантов")
	}
	return obj{"prompt": obj{"step": step, "type": "select", "label": label, "options": options}}, nil
}
func robotOptions(ds []DeviceInfo) []obj {
	out := make([]obj, 0, len(ds))
	for _, d := range ds {
		out = append(out, obj{"value": d.ID, "label": d.Name + " · " + d.Model})
	}
	return out
}
func roomOptions(info DeviceInfo, p preferences) []obj {
	out := make([]obj, 0, len(info.Rooms))
	for _, r := range info.Rooms {
		access := "разрешена"
		if p.Invalid {
			access = "заблокирована"
		} else if len(p.Scope) > 0 {
			access = "запрещена"
			for _, id := range p.Scope[info.ID] {
				if id == r.ID {
					access = "разрешена"
					break
				}
			}
		}
		for _, id := range p.Denied[info.ID] {
			if !p.Invalid && id == r.ID {
				access = "запрещена"
				break
			}
		}
		out = append(out, obj{"value": fmt.Sprintf("%s:%d", info.ID, r.ID), "label": r.Name + " · " + access})
	}
	return out
}
func (v *vendor) currentPrefs() preferences { v.mu.Lock(); defer v.mu.Unlock(); return v.prefsLocked() }
func (v *vendor) confirmedRoom(ctx context.Context, robot string, id int64) (Room, error) {
	info, e := v.rooms(ctx, robot)
	if e != nil {
		return Room{}, errors.New("Активная карта недоступна. Проверьте карту в приложении Roborock и повторите.")
	}
	for _, room := range info.Rooms {
		if room.ID == id {
			return room, nil
		}
	}
	return Room{}, errors.New("Комната отсутствует на текущей карте. Обновите список.")
}
func (v *vendor) knownRobot(id string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.devices[id]
	return ok
}
func (v *vendor) wizard(ctx context.Context, action, step, value string) (any, error) {
	if step == "" {
		devices, e := v.discover(ctx)
		if e != nil {
			return nil, e
		}
		return selectPrompt("robot", "Выберите пылесос", robotOptions(devices))
	}
	switch action {
	case "rename-robot":
		if step == "robot" {
			if !v.knownRobot(value) {
				return nil, errors.New("Пылесос не найден")
			}
			return prompt("name-"+value, "text", "Как называть пылесос?"), nil
		}
		if strings.HasPrefix(step, "name-") {
			id := strings.TrimPrefix(step, "name-")
			if !robotIDPattern.MatchString(id) || !v.knownRobot(id) {
				return nil, errors.New("Пылесос не найден")
			}
			name, e := validAlias(value)
			if e != nil {
				return nil, e
			}
			if e = v.editPreferences(func(p *preferences) error {
				if p.Aliases == nil {
					p.Aliases = map[string]string{}
				}
				p.Aliases[id] = name
				return nil
			}); e != nil {
				return nil, e
			}
			return obj{"message": "Имя пылесоса сохранено: " + name}, nil
		}
	case "manage-rooms":
		if step == "robot" {
			if !v.knownRobot(value) {
				return nil, errors.New("Пылесос не найден")
			}
			info, e := v.rooms(ctx, value)
			if e != nil {
				return nil, errors.New("Активная карта недоступна. Откройте карту в Roborock и повторите.")
			}
			return selectPrompt("room", "Выберите комнату", roomOptions(info, v.currentPrefs()))
		}
		if step == "room" {
			robot, id, e := decodeRoomSelection(value)
			if e != nil {
				return nil, e
			}
			rm, e := v.confirmedRoom(ctx, robot, id)
			if e != nil {
				return nil, e
			}
			return selectPrompt(roomStep("r", robot, id), rm.Name+": что сделать?", []obj{
				{"value": "rename", "label": "Переименовать для Джарвиса"},
				{"value": "allow", "label": "Разрешить уборку этой комнаты"},
				{"value": "deny", "label": "Запретить уборку этой комнаты"},
			})
		}
		if strings.HasPrefix(step, "r-") || strings.HasPrefix(step, "n-") {
			robot, id, e := decodeRoomStep(step)
			if e != nil {
				return nil, e
			}
			rm, e := v.confirmedRoom(ctx, robot, id)
			if e != nil {
				return nil, e
			}
			if strings.HasPrefix(step, "r-") && value == "rename" {
				return prompt(roomStep("n", robot, id), "text", "Новое имя комнаты"), nil
			}
			choice := value
			if strings.HasPrefix(step, "n-") {
				choice = "rename"
			}
			if choice != "rename" && choice != "allow" && choice != "deny" {
				return nil, errors.New("Неизвестное действие")
			}
			if e = v.editPreferences(func(p *preferences) error { return p.editRoom(robot, id, choice, value) }); e != nil {
				return nil, e
			}
			switch choice {
			case "rename":
				return obj{"message": "Имя комнаты сохранено: " + strings.TrimSpace(value)}, nil
			case "allow":
				return obj{"message": "Уборка комнаты разрешена: " + rm.Name}, nil
			default:
				return obj{"message": "Уборка комнаты запрещена: " + rm.Name}, nil
			}
		}
	}
	return nil, errors.New("Некорректный шаг настройки")
}
func (v *vendor) preferencesStatus() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.scopeInvalid {
		return "Настройки доступа отсутствуют или повреждены; запуск уборки заблокирован."
	}
	if !v.prefsLoaded {
		return "Настройки не загружены."
	}
	scope := v.movementScope
	heading := "Локальные настройки сохранены. Разрешены только:"
	if len(scope) == 0 {
		if len(v.deniedRooms) == 0 {
			return "Локальные настройки сохранены. Все комнаты разрешены."
		}
		scope = v.deniedRooms
		heading = "Локальные настройки сохранены. Исключены комнаты:"
	}
	parts := []string{heading}
	for robot, ids := range scope {
		name := v.aliases[robot]
		if name == "" {
			name = "Пылесос"
		}
		rooms := []string{}
		for _, id := range ids {
			label := v.roomAliases[robot][fmt.Sprint(id)]
			if label == "" {
				label = fmt.Sprintf("комната %d", id)
			}
			rooms = append(rooms, label)
		}
		if len(rooms) == 0 {
			rooms = append(rooms, "нет")
		}
		parts = append(parts, name+": "+strings.Join(rooms, ", "))
	}
	result := strings.Join(parts, "; ")
	if len([]rune(result)) > 480 {
		result = string([]rune(result)[:480]) + "…"
	}
	return result
}
