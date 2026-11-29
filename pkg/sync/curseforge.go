package sync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
)

const curseFileIndex = ".cam-curseforge-files.json"

func RecoverCurseForgeInstance(path string) error {
	unlock, err := lockInstance(path)
	if err != nil {
		return err
	}
	defer unlock()
	return recoverTransaction(path)
}

// Extra pack assets may live outside standard folders (e.g. packmenu).
// Only explicitly declared files are imported from those directories.
func curseOverrideAllowed(rel string) bool {
	folder, _, nested := strings.Cut(strings.ToLower(rel), "/")
	if strings.HasPrefix(folder, ".") || isProtectedPlayerFile(rel) {
		return false
	}
	switch folder {
	case "assets", "libraries", "versions", "runtimes", "natives", "downloads":
		return false
	}
	if nested {
		return true
	}
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".properties", ".toml", ".cfg", ".zs", ".mcmeta", ".png":
		return true
	}
	return false
}

// Sync installed CurseForge files locally. The index owns only files previously
// imported from the pack. Personal data is seeded once and never indexed.
func SyncCurseForgeFiles(source, dest string, folders, overrides []string, first bool, profile []byte) error {
	src, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer src.Close()
	return withFileTransaction(dest, func(stage string) error {
		previous := map[string]string{}
		if !first {
			data, err := os.ReadFile(filepath.Join(dest, curseFileIndex))
			if err != nil {
				return fmt.Errorf("không đọc được lịch sử đồng bộ: %w", err)
			}
			if err = json.Unmarshal(data, &previous); err != nil || previous == nil {
				return errors.New("lịch sử đồng bộ CurseForge không hợp lệ")
			}
		}
		fileKey := func(rel string) string {
			if runtime.GOOS == "windows" {
				return strings.ToLower(rel)
			}
			return rel
		}
		oldHashes := make(map[string]string, len(previous))
		for rel, digest := range previous {
			oldHashes[fileKey(rel)] = digest
		}
		next := map[string]string{}
		var installs, removals []string
		fileHash := func(rel string) (string, error) {
			path, err := transactionPath(dest, rel)
			if err != nil {
				return "", err
			}
			info, err := os.Lstat(path)
			if os.IsNotExist(err) {
				return "", nil
			}
			if err != nil {
				return "", err
			}
			if !info.Mode().IsRegular() {
				return "", fmt.Errorf("tệp đích không hợp lệ: %s", rel)
			}
			f, err := os.Open(path)
			if err != nil {
				return "", err
			}
			defer f.Close()
			hash := sha256.New()
			if _, err = io.Copy(hash, f); err != nil {
				return "", err
			}
			return hex.EncodeToString(hash.Sum(nil)), nil
		}
		copyEntry := func(rel string, managed bool) error {
			input, err := src.Open(filepath.FromSlash(rel))
			if err != nil {
				return err
			}
			defer input.Close()
			hash := sha256.New()
			if managed {
				if _, err := io.Copy(hash, input); err != nil {
					return err
				}
				digest := hex.EncodeToString(hash.Sum(nil))
				next[rel] = digest
				// Preserve local changes when the source is unchanged.
				if oldHashes[fileKey(rel)] == digest {
					return nil
				}
				local, err := fileHash(rel)
				if err != nil {
					return err
				}
				if local == digest {
					return nil
				}
				if local != "" && local != oldHashes[fileKey(rel)] {
					return fmt.Errorf("cả hai bên đã đổi %s. Hãy sao lưu rồi dời tệp này khỏi bản CamLauncher và đồng bộ lại", rel)
				}
				if _, err = input.Seek(0, io.SeekStart); err != nil {
					return err
				}
				hash.Reset()
			}
			path := filepath.Join(stage, filepath.FromSlash(rel))
			if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				return err
			}
			out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
			if err != nil {
				return err
			}
			var writer io.Writer = out
			if managed {
				writer = io.MultiWriter(out, hash)
			}
			_, err = io.Copy(writer, input)
			err = errors.Join(err, out.Close())
			if err != nil {
				return err
			}
			if managed && next[rel] != hex.EncodeToString(hash.Sum(nil)) {
				return fmt.Errorf("CurseForge đang thay đổi %s, hãy đồng bộ lại", rel)
			}
			installs = append(installs, rel)
			return nil
		}
		roots := slices.Clone(folders)
		if first {
			roots = append(roots, "saves", "screenshots", "options.txt", "optionsof.txt", "servers.dat")
		}
		for _, folder := range roots {
			info, err := src.Lstat(folder)
			if os.IsNotExist(err) {
				continue
			} else if err != nil {
				return err
			}
			managed := slices.Contains(folders, folder)
			if managed && !info.IsDir() {
				return fmt.Errorf("thư mục modpack không hợp lệ: %s", folder)
			}
			err = fs.WalkDir(src.FS(), folder, func(rel string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() {
					return nil
				}
				if !d.Type().IsRegular() {
					return fmt.Errorf("không thể đồng bộ liên kết hay tệp đặc biệt %s", rel)
				}
				return copyEntry(rel, managed)
			})
			if err != nil {
				return err
			}
		}
		for _, entry := range overrides {
			rel := strings.ReplaceAll(entry, "\\", "/")
			if !fs.ValidPath(rel) || strings.Contains(rel, ":") {
				return fmt.Errorf("đường dẫn override không hợp lệ: %s", entry)
			}
			if _, err := filepath.Localize(rel); err != nil {
				return err
			}
			folder, _, _ := strings.Cut(strings.ToLower(rel), "/")
			if slices.Contains(folders, folder) || !curseOverrideAllowed(rel) {
				continue
			}
			if _, done := next[rel]; done {
				continue
			}
			info, err := src.Lstat(filepath.FromSlash(rel))
			if os.IsNotExist(err) {
				continue
			} // CurseForge can retain entries removed by the player.
			if err != nil {
				return err
			}
			if info.IsDir() {
				continue
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("tệp override không hợp lệ: %s", rel)
			}
			if err = copyEntry(rel, true); err != nil {
				return err
			}
		}
		seen := map[string]bool{}
		for rel := range next {
			seen[fileKey(rel)] = true
		}
		for rel, digest := range previous {
			folder, _, _ := strings.Cut(rel, "/")
			if !fs.ValidPath(rel) || (!slices.Contains(folders, folder) && !curseOverrideAllowed(rel)) || strings.ContainsAny(rel, "\\:") {
				return errors.New("đường dẫn trong lịch sử đồng bộ không hợp lệ")
			}
			if seen[fileKey(rel)] {
				continue
			}
			current, err := fileHash(rel)
			if err != nil {
				return err
			}
			if current != "" && current == digest {
				removals = append(removals, rel)
			}
		}
		index, err := json.Marshal(next)
		if err != nil {
			return err
		}
		for name, data := range map[string][]byte{"minecraftinstance.json": profile, curseFileIndex: index} {
			if err = os.WriteFile(filepath.Join(stage, name), data, 0644); err != nil {
				return err
			}
			installs = append(installs, name)
		}
		sort.Strings(installs)
		sort.Strings(removals)
		return commitFiles(dest, stage, removals, installs)
	})
}
