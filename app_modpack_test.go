package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"Aether/pkg/models"
	"Aether/pkg/storage"
)

func TestFriendPackRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	app := &App{store: storage.NewStore()}
	source := models.Instance{Name: "Gói của bạn", GameVersion: "1.20.1", Loader: "forge", LoaderVersion: "47.4.10", MaxMemoryMB: 6144, Path: filepath.Join(dir, "source"), JVMArgs: "private"}
	files := map[string]string{"mods/example.jar.disabled": "jar", "config/nested/pack.toml": "setting", "saves/private/level.dat": "world", "logs/latest.log": "log", "servers.dat": "private"}
	for name, value := range files {
		p := filepath.Join(source.Path, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(dir, "share.campack")
	if err := writeModpack(&source, archive); err != nil {
		t.Fatal(err)
	}
	inst, err := app.importModpack(archive)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range files {
		data, err := os.ReadFile(filepath.Join(inst.Path, name))
		if name == "mods/example.jar.disabled" || name == "config/nested/pack.toml" {
			if err != nil || string(data) != value {
				t.Fatalf("missing %s: %v", name, err)
			}
		} else if !os.IsNotExist(err) {
			t.Fatalf("exported %s", name)
		}
	}
	reloaded := storage.NewStore().GetInstance(inst.ID)
	if reloaded == nil || reloaded.Name != source.Name || reloaded.Path != inst.Path || reloaded.LoaderVersion != source.LoaderVersion || reloaded.GameVersion != source.GameVersion || reloaded.JVMArgs != "" || reloaded.MaxMemoryMB != 6144 {
		t.Fatalf("import lost metadata: %+v", reloaded)
	}
	second, err := app.importModpack(archive)
	if err != nil || second.Path == inst.Path {
		t.Fatalf("second import: %v", err)
	}
}

func TestFriendPackRejectsUnexpectedEntry(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	app := &App{store: storage.NewStore()}
	before := len(app.GetInstances())
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	index, _ := z.Create(packIndex)
	json.NewEncoder(index).Encode(packManifest{Format: 1, Name: "test", GameVersion: "1.20.1"})
	for _, name := range []string{"mods/ok.jar", "mods/../saves/private"} {
		w, _ := z.Create(name)
		w.Write([]byte("test"))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "bad.campack")
	if err := os.WriteFile(archive, data.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.importModpack(archive); err == nil {
		t.Fatal("accepted invalid file")
	}
	stages, _ := filepath.Glob(filepath.Join(app.store.LauncherDir, ".import-*"))
	if len(stages) != 0 || len(app.GetInstances()) != before {
		t.Fatal("left a partial import")
	}
}
