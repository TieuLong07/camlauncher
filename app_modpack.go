package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"Aether/pkg/models"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const packIndex = "cam-pack.json"
const maxPackBytes = 16 << 30
const maxPackEntries = 100000

var packFolders = []string{"mods", "config", "defaultconfigs", "resourcepacks", "shaderpacks", "kubejs", "scripts", "global_packs", "paxi", "patchouli_books"}
var versionToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+ -]{0,127}$`)

type packManifest struct {
	Format                                                int
	Name, GameVersion, Loader, LoaderVersion, VersionType string
	MaxMemoryMB                                           int
}

func (m packManifest) valid() bool {
	return m.Format == 1 && strings.TrimSpace(m.Name) != "" && len(m.Name) <= 256 &&
		versionToken.MatchString(m.GameVersion) && (m.LoaderVersion == "" || versionToken.MatchString(m.LoaderVersion)) &&
		slices.Contains([]string{"", "vanilla", "fabric", "forge", "neoforge"}, m.Loader)
}

func (a *App) ExportModpack(id string) (string, error) {
	inst := a.store.GetInstance(id)
	if inst == nil {
		return "", errors.New("không tìm thấy bản cài")
	}
	dest, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Lưu modpack để gửi cho bạn bè", DefaultFilename: filepath.Base(inst.Path) + ".campack", Filters: packFilters()})
	if err != nil || dest == "" {
		return "", err
	}
	// Keep staging files out of the instance being walked.
	rel, err := filepath.Rel(inst.Path, dest)
	if err == nil && filepath.IsLocal(rel) {
		return "", errors.New("hãy lưu gói bên ngoài thư mục bản cài")
	}
	return dest, writeModpack(inst, dest)
}

func packFilters() []runtime.FileFilter {
	return []runtime.FileFilter{{DisplayName: "CamLauncher modpack (*.campack)", Pattern: "*.campack"}}
}

func writeModpack(inst *models.Instance, dest string) error {
	m := packManifest{1, inst.Name, inst.GameVersion, inst.Loader, inst.LoaderVersion, inst.VersionType, inst.MaxMemoryMB}
	if !m.valid() {
		return errors.New("thông tin phiên bản modpack không hợp lệ")
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".campack-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	z := zip.NewWriter(tmp)
	index, err := z.Create(packIndex)
	if err != nil {
		return err
	}
	if err = json.NewEncoder(index).Encode(m); err != nil {
		return err
	}
	root, err := os.OpenRoot(inst.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	var total int64
	count := 1
	for _, folder := range packFolders {
		info, err := root.Lstat(folder)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			continue
		}
		err = fs.WalkDir(root.FS(), folder, func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !d.Type().IsRegular() || name == folder {
				return nil
			}
			f, err := root.Open(filepath.FromSlash(name))
			if err != nil {
				return err
			}
			defer f.Close()
			w, err := z.Create(name)
			if err != nil {
				return err
			}
			n, err := io.Copy(w, io.LimitReader(f, maxPackBytes-total+1))
			total += n
			count++
			if total > maxPackBytes || count > maxPackEntries {
				return errors.New("modpack quá lớn")
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	if err = z.Close(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

func (a *App) ImportModpack() (*models.Instance, error) {
	file, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Nhập modpack từ bạn bè", Filters: packFilters()})
	if err != nil || file == "" {
		return nil, err
	}
	return a.importModpack(file)
}

func (a *App) importModpack(file string) (*models.Instance, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	if len(z.File) > maxPackEntries {
		return nil, errors.New("modpack có quá nhiều tệp")
	}
	f, err := z.Open(packIndex)
	if err != nil {
		return nil, errors.New("thiếu thông tin modpack CamLauncher")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil {
		return nil, err
	}
	var m packManifest
	if len(data) > 8192 || json.Unmarshal(data, &m) != nil || !m.valid() {
		return nil, errors.New("thông tin modpack không hợp lệ")
	}
	stage, err := os.MkdirTemp(a.store.LauncherDir, ".import-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	var total uint64
	seenIndex := false
	for _, entry := range z.File {
		if entry.Name == packIndex && !seenIndex {
			seenIndex = true
			continue
		}
		folder, _, ok := strings.Cut(entry.Name, "/")
		path, err := filepath.Localize(entry.Name)
		if !ok || err != nil || !slices.Contains(packFolders, folder) || strings.ContainsAny(entry.Name, `\:`) || !entry.Mode().IsRegular() {
			return nil, fmt.Errorf("tệp không hợp lệ: %s", entry.Name)
		}
		if entry.UncompressedSize64 > maxPackBytes-total {
			return nil, errors.New("modpack quá lớn")
		}
		total += entry.UncompressedSize64
		if err = extractPackFile(entry, filepath.Join(stage, path)); err != nil {
			return nil, err
		}
	}
	id := uuid.NewString()
	ram := m.MaxMemoryMB
	if ram < 1024 || ram > 131072 {
		ram = 4096
	}
	inst := models.Instance{ID: id, Name: m.Name, GameVersion: m.GameVersion, VersionType: m.VersionType, Loader: m.Loader, LoaderVersion: m.LoaderVersion, Icon: "cube", MinMemoryMB: 1024, MaxMemoryMB: ram, CreatedAt: time.Now()}
	if err = a.store.RegisterImportedInstance(&inst, stage); err != nil {
		return nil, err
	}
	return &inst, nil
}

func extractPackFile(entry *zip.File, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	src, err := entry.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, src)
	return errors.Join(err, out.Close())
}
