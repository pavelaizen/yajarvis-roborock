package main

import (
	"strings"
	"testing"
)

func TestRoomOptionsDisplayNamesAndPermissionWithoutRawRobotID(t *testing.T) {
	info := DeviceInfo{ID: "rr-example", Name: "Белый", Rooms: []Room{{ID: 1, Name: "Ванная"}, {ID: 3, Name: "Зал"}}}
	opt := roomOptions(info, preferences{Scope: map[string][]int64{"rr-example": {1}}})
	if len(opt) != 2 || opt[0]["value"] != "rr-example:1" || !strings.Contains(opt[0]["label"].(string), "Ванная") || !strings.Contains(opt[0]["label"].(string), "разрешена") || !strings.Contains(opt[1]["label"].(string), "запрещена") || strings.Contains(opt[0]["label"].(string), "rr-example") {
		t.Fatalf("bad room options: %+v", opt)
	}
}
func TestDecodeRoomSelectionValidatesShape(t *testing.T) {
	id, room, e := decodeRoomSelection("rr-0123456789abcdef:18")
	if e != nil || id != "rr-0123456789abcdef" || room != 18 {
		t.Fatal(id, room, e)
	}
	for _, s := range []string{"rr-foo:18", "rr-0123456789abcdef:0", "rr-0123456789abcdef:bad", ""} {
		if _, _, e := decodeRoomSelection(s); e == nil {
			t.Fatal("accepted", s)
		}
	}
}
