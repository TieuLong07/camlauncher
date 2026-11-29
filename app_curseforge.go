package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"Aether/pkg/models"
	"Aether/pkg/storage"
	modsync "Aether/pkg/sync"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) ImportCurseForgeInstance() (*models.Instance, error) {
	options := runtime.OpenDialogOptions{Title: "Chọn thư mục của một bản cài CurseForge (chứa minecraftinstance.json)"}
	if home, err := os.UserHomeDir(); err == nil {
		dir := filepath.Join(home, "curseforge", "minecraft", "Instances")
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			options.DefaultDirectory = dir
		}
	}
	source, err := runtime.OpenDirectoryDialog(a.ctx, options)
	if err != nil || source == "" {
		return nil, err
	}
	return a.syncCurseForge(source, "")
}

func (a *App) SyncCurseForgeInstance(id string) (*models.Instance, error) {
	inst := a.store.GetInstance(id)
	if inst == nil || inst.CurseForgeSource == "" {
		return nil, errors.New("bản cài chưa liên kết với CurseForge")
	}
	return a.syncCurseForge(inst.CurseForgeSource, id)
}

func (a *App) syncCurseForge(source, id string) (*models.Instance, error) {
	a.curseMu.Lock()
	defer a.curseMu.Unlock()
	source, err := filepath.Abs(source)
	if err != nil {
		return nil, err
	}
	source, err = filepath.EvalSymlinks(source)
	if err != nil {
		return nil, fmt.Errorf("không tìm thấy thư mục CurseForge: %w", err)
	}
	launcherRoot, err := filepath.EvalSymlinks(a.store.LauncherDir)
	if err != nil {
		return nil, err
	}
	inside, _ := filepath.Rel(launcherRoot, source)
	parent, _ := filepath.Rel(source, launcherRoot)
	if filepath.IsLocal(inside) || filepath.IsLocal(parent) {
		return nil, errors.New("hãy chọn bản cài CurseForge bên ngoài thư mục CamLauncher")
	}
	profile, err := storage.ReadCurseForgeProfile(source)
	if err != nil {
		return nil, err
	}
	fresh := models.Instance{ID: uuid.NewString(), Name: profile.Name, VersionType: "release", Icon: "cube", MinMemoryMB: 1024, MaxMemoryMB: 4096, CreatedAt: time.Now(), CurseForgeSource: source}
	if err := profile.Apply(&fresh); err != nil {
		return nil, err
	}
	if fresh.Loader == "quilt" {
		return nil, errors.New("CamLauncher chưa hỗ trợ chạy modpack Quilt")
	}
	if profile.AllocatedMemory >= 1024 && profile.AllocatedMemory <= 131072 {
		fresh.MaxMemoryMB = profile.AllocatedMemory
	}
	var existing *models.Instance
	for _, inst := range a.store.GetInstances() {
		if strings.EqualFold(inst.CurseForgeSource, source) && (id == "" || id == inst.ID) {
			existing = &inst
			break
		}
	}
	if existing == nil && id != "" {
		return nil, errors.New("bản cài đã đổi trong lúc đồng bộ")
	}
	overrides := profile.Overrides
	profile.Overrides = nil
	data, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	folders := append(append([]string{}, packFolders...), "datapacks", "resources", "openloader", "coremods", "structures", "global_data_packs", "global_resource_packs", "groovy", "crafttweaker", "schematics", "fancymenu")
	if existing != nil {
		if a.GetWorldPort(existing.ID) >= 0 {
			return nil, errors.New("hãy đóng Minecraft của bản cài này trước khi đồng bộ")
		}
		if err = modsync.SyncCurseForgeFiles(source, existing.Path, folders, overrides, false, data); err != nil {
			return nil, err
		}
		return a.store.GetInstance(existing.ID), nil
	}
	stage, err := os.MkdirTemp(a.store.LauncherDir, ".curse-import-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	if err = modsync.SyncCurseForgeFiles(source, stage, folders, overrides, true, data); err != nil {
		return nil, err
	}
	if err = a.store.RegisterImportedInstance(&fresh, stage); err != nil {
		return nil, err
	}
	return &fresh, nil
}
