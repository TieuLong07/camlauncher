package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Aether/pkg/storage"
)

func TestCurseForgeSync(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	app := &App{store: storage.NewStore()}
	source := t.TempDir()
	put := func(dir, path, value string) {
		t.Helper()
		target := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(dir, path, value string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil || string(data) != value {
			t.Fatalf("%s: got %q, %v", path, data, err)
		}
	}
	profile := func(version string) {
		put(source, "minecraftinstance.json", fmt.Sprintf(`{"name":"Gói thử","gameVersion":"1.20.1","baseModLoader":{"name":"forge-%s","type":1},"modpackOverrides":["packmenu\\background.png","saves\\world\\level.dat"],"allocatedMemory":6144}`, version))
	}
	profile("47.2.20")
	for _, file := range []string{"mods/old.jar", "config/pack.cfg", "packmenu/background.png", "saves/world/level.dat", "options.txt"} {
		put(source, file, "v1")
	}
	inst, err := app.syncCurseForge(source, "")
	if err != nil {
		t.Fatal(err)
	}
	if inst.Loader != "forge" || inst.LoaderVersion != "47.2.20" || inst.MaxMemoryMB != 6144 {
		t.Fatalf("wrong profile %+v", inst)
	}
	check(inst.Path, "packmenu/background.png", "v1")
	check(inst.Path, "saves/world/level.dat", "v1")
	check(inst.Path, "options.txt", "v1")
	put(inst.Path, "saves/world/level.dat", "local world")
	put(inst.Path, "mods/personal.jar", "extra")
	put(inst.Path, "config/pack.cfg", "edited locally")
	put(source, "mods/new.jar", "new")
	put(source, "packmenu/background.png", "v2")
	put(source, "saves/world/level.dat", "new source world")
	if err = os.Remove(filepath.Join(source, "mods/old.jar")); err != nil {
		t.Fatal(err)
	}
	profile("47.3.11")
	again, err := app.SyncCurseForgeInstance(inst.ID)
	if err != nil || again.ID != inst.ID || again.LoaderVersion != "47.3.11" {
		t.Fatalf("resync: %+v %v", again, err)
	}
	if _, err = os.Stat(filepath.Join(inst.Path, "mods/old.jar")); !os.IsNotExist(err) {
		t.Fatal("stale mod")
	}
	check(inst.Path, "mods/new.jar", "new")
	check(inst.Path, "mods/personal.jar", "extra")
	check(inst.Path, "saves/world/level.dat", "local world")
	check(source, "saves/world/level.dat", "new source world")
	check(inst.Path, "config/pack.cfg", "edited locally")
	check(inst.Path, "packmenu/background.png", "v2")
	reloaded := storage.NewStore().GetInstance(inst.ID)
	if reloaded == nil || reloaded.CurseForgeSource == "" || reloaded.LoaderVersion != "47.3.11" {
		t.Fatal("lost linked profile on restart")
	}
	count := len(app.GetInstances())
	same, err := app.syncCurseForge(source, "")
	if err != nil || same.ID != inst.ID || len(app.GetInstances()) != count {
		t.Fatal("duplicate import", err)
	}
	put(source, "config/pack.cfg", "updated from CF")
	put(source, "mods/new.jar", "uncommitted")
	if _, err = app.SyncCurseForgeInstance(inst.ID); err == nil || !strings.Contains(err.Error(), "pack.cfg") {
		t.Fatal("expected a file conflict", err)
	}
	check(inst.Path, "mods/new.jar", "new")
	check(inst.Path, "config/pack.cfg", "edited locally")
	app.gameInstanceID = inst.ID
	if _, err = app.SyncCurseForgeInstance(inst.ID); err == nil || !strings.Contains(err.Error(), "Minecraft") {
		t.Fatal("synced a running instance")
	}
}

func TestCurseForgeRejectsIncompleteImport(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	app := &App{store: storage.NewStore()}
	src := t.TempDir()
	start := len(app.GetInstances())
	for _, doc := range []string{`{}`, `{"gameVersion":"1.20.1","baseModLoader":{"name":"quilt-0.25.0"}}`, `{"gameVersion":"1.20.1","modpackOverrides":["../bad"]}`} {
		if err := os.WriteFile(filepath.Join(src, "minecraftinstance.json"), []byte(doc), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := app.syncCurseForge(src, ""); err == nil {
			t.Fatal("accepted", doc)
		}
	}
	if len(app.GetInstances()) != start {
		t.Fatal("partial instance")
	}
	if _, err := os.Stat(filepath.Join(src, "ticalauncher_instance.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("source modified")
	}
}
