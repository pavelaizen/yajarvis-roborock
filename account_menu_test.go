package main

import (
	"context"
	"encoding/json"
	r "github.com/portpowered/go-roborock/pkg/roborock"
	"os"
	"strings"
	"testing"
)

func testPanel(t *testing.T, v *vendor, step, value string) string {
	t.Helper()
	req, _ := json.Marshal(obj{"action": "login", "step": step, "value": value})
	out, e := panel(context.Background(), v, &jobs{}, req)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(out)
	return string(b)
}
func TestConnectedAccountOffersDisconnectInsteadOfEmail(t *testing.T) {
	v := &vendor{auth: &r.AuthContext{Token: "test-only"}}
	result := testPanel(t, v, "", "")
	if !strings.Contains(result, "Отключить аккаунт") || strings.Contains(result, "Roborock account email") {
		t.Fatal(result)
	}
}
func TestDisconnectConfirmationAndLocalCredentials(t *testing.T) {
	t.Chdir(t.TempDir())
	v := &vendor{auth: &r.AuthContext{Token: "test-only"}, aliases: map[string]string{"example": "Robot"}}
	if e := savePrivate("account.json", v.auth); e != nil {
		t.Fatal(e)
	}
	result := testPanel(t, v, "account-menu", "disconnect")
	if !strings.Contains(result, "Отключить") || v.auth == nil {
		t.Fatal("disconnect without confirmation")
	}
	testPanel(t, v, "disconnect-confirm", "cancel")
	if v.auth == nil {
		t.Fatal("cancel disconnected")
	}
	testPanel(t, v, "account-menu", "disconnect")
	testPanel(t, v, "disconnect-confirm", "confirm")
	if _, e := os.Stat("account.json"); !os.IsNotExist(e) {
		t.Fatal("local credentials remain")
	}
	if v.auth != nil || v.aliases["example"] != "Robot" {
		t.Fatal("account still present or unrelated alias changed")
	}
	if !strings.Contains(testPanel(t, v, "", ""), "Roborock account email") {
		t.Fatal("login not offered")
	}
}
