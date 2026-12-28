package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReadOnlyBlocksMovement(t *testing.T) {
	v := &vendor{}
	j := &jobs{}
	for _, name := range []string{"roborock_plan", "roborock_return_dock"} {
		p, _ := json.Marshal(map[string]any{"name": name, "arguments": map[string]any{"robot": "test"}})
		if _, e := callTool(context.Background(), v, j, p); e == nil {
			t.Fatalf("%s allowed with movement disabled", name)
		}
	}
}
func TestRestartDoesNotResume(t *testing.T) {
	cwd, _ := os.Getwd()
	dir := t.TempDir()
	if e := os.Chdir(dir); e != nil {
		t.Fatal(e)
	}
	defer os.Chdir(cwd)
	if e := savePrivate("job.json", Job{Status: "running", Step: 1, Total: 2}); e != nil {
		t.Fatal(e)
	}
	j := newJobs(&vendor{})
	if j.status().Status != "interrupted" || j.busy() {
		t.Fatal("interrupted job resumed")
	}
	f, e := os.Stat(filepath.Join(dir, "job.json"))
	if e != nil || f.Mode().Perm() != 0600 {
		t.Fatal("job permissions not private")
	}
}
func TestProtocolReadOnly(t *testing.T) {
	cwd, _ := os.Getwd()
	if e := os.Chdir(t.TempDir()); e != nil {
		t.Fatal(e)
	}
	defer os.Chdir(cwd)
	var in, out bytes.Buffer
	_ = writeFrame(&in, obj{"method": "init", "params": obj{"api": 1, "settings": obj{}}})
	_ = writeFrame(&in, obj{"method": "tool", "params": obj{"name": "roborock_list", "arguments": obj{}}})
	_ = writeFrame(&in, obj{"method": "panel.action", "params": obj{"action": "login", "step": "", "value": ""}})
	_ = writeFrame(&in, obj{"method": "shutdown", "params": nil})
	if e := serve(&in, &out); e != nil && e != io.EOF {
		t.Fatal(e)
	}
	b, e := readFrame(&out)
	if e != nil || !bytes.Contains(b, []byte("roborock_plan")) {
		t.Fatalf("bad init %s %v", b, e)
	}
	b, e = readFrame(&out)
	if e != nil || !bytes.Contains(b, []byte("sign in through plugin settings")) {
		t.Fatalf("unexpected unauthorized list %s %v", b, e)
	}
	b, e = readFrame(&out)
	if e != nil || !bytes.Contains(b, []byte("Roborock account email")) {
		t.Fatalf("login unavailable %s %v", b, e)
	}
}
