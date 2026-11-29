package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"Aether/pkg/models"
)

type curseLoader struct {
	Name             string `json:"name"`
	Type             int    `json:"type"`
	ForgeVersion     string `json:"forgeVersion,omitempty"`
	MinecraftVersion string `json:"minecraftVersion,omitempty"`
}

// Only these fields from minecraftinstance.json belong in the CamLauncher copy.
type CurseForgeProfile struct {
	Overrides       []string    `json:"modpackOverrides,omitempty"`
	Name            string      `json:"name"`
	GameVersion     string      `json:"gameVersion"`
	AllocatedMemory int         `json:"allocatedMemory,omitempty"`
	Base            curseLoader `json:"baseModLoader"`
	Installed       curseLoader `json:"installedModLoader"`
}

func ReadCurseForgeProfile(dir string) (CurseForgeProfile, error) {
	var p CurseForgeProfile
	root, err := os.OpenRoot(dir)
	if err != nil {
		return p, err
	}
	defer root.Close()
	info, err := root.Lstat("minecraftinstance.json")
	if os.IsNotExist(err) {
		return p, errors.New("hãy chọn thư mục của một bản cài CurseForge có minecraftinstance.json")
	}
	if err != nil {
		return p, err
	}
	if !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return p, errors.New("minecraftinstance.json không hợp lệ")
	}
	f, err := root.Open("minecraftinstance.json")
	if err != nil {
		return p, err
	}
	defer f.Close()
	if err = json.NewDecoder(f).Decode(&p); err != nil {
		return p, fmt.Errorf("không đọc được minecraftinstance.json: %w", err)
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		p.Name = filepath.Base(dir)
	}
	if p.GameVersion == "" {
		p.GameVersion = p.Base.MinecraftVersion
	}
	return p, nil
}

var curseVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+ -]{0,127}$`)

func (p CurseForgeProfile) Apply(inst *models.Instance) error {
	if !curseVersion.MatchString(p.GameVersion) {
		return errors.New("phiên bản Minecraft trong CurseForge không hợp lệ")
	}
	loader := p.Installed
	if loader.Name == "" {
		loader = p.Base
	}
	name := strings.ToLower(strings.TrimSpace(loader.Name))
	kind := "vanilla"
	for _, candidate := range []string{"neoforge", "fabric", "quilt", "forge"} {
		if strings.Contains(name, candidate) {
			kind = candidate
			break
		}
	}
	if kind == "vanilla" {
		code := loader.Type
		if code == 0 {
			code = p.Base.Type
		}
		if known := map[int]string{1: "forge", 4: "fabric", 5: "quilt", 6: "neoforge"}[code]; known != "" {
			kind = known
		} else if code != 0 || (name != "" && name != "vanilla") {
			return fmt.Errorf("CamLauncher chưa hỗ trợ loader %q", loader.Name)
		}
	}
	version := ""
	if kind != "vanilla" {
		version = loader.ForgeVersion
		if version == "" {
			if index := strings.Index(name, kind); index >= 0 {
				version = name[index+len(kind):]
			} else {
				version = name
			}
		}
		version = strings.TrimPrefix(version, kind+"-")
		version = strings.TrimLeft(version, "-_ ")
		version = strings.TrimPrefix(version, "loader-")
		version = strings.TrimPrefix(version, p.GameVersion+"-")
		version = strings.TrimSuffix(version, "-"+p.GameVersion)
		if !curseVersion.MatchString(version) {
			return fmt.Errorf("thiếu phiên bản loader %s của CurseForge", kind)
		}
	}
	inst.GameVersion = p.GameVersion
	inst.Loader = kind
	inst.LoaderVersion = version
	return nil
}

// The small published profile and the mods are committed by the same file
// transaction, so the loader follows the installed snapshot even after a restart.
func loadLinkedVersion(inst *models.Instance) {
	if inst.CurseForgeSource != "" {
		if profile, err := ReadCurseForgeProfile(inst.Path); err == nil {
			_ = profile.Apply(inst)
		}
	}
}
