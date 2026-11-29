package modrinth

import (
	"Aether/pkg/models"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const ModrinthAPIBase = "https://api.modrinth.com/v2"
const userAgent = "CamLauncher (contact: hello@owlys.io.vn)"

type SearchResponse struct {
	Hits      []Hit `json:"hits"`
	TotalHits int   `json:"total_hits"`
}

type Hit struct {
	ProjectID   string   `json:"project_id"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	IconURL     string   `json:"icon_url"`
	Author      string   `json:"author"`
	Downloads   int      `json:"downloads"`
	Follows     int      `json:"follows"`
	Categories  []string `json:"categories"`
	Versions    []string `json:"versions"`
	ClientSide  string   `json:"client_side"`
	ServerSide  string   `json:"server_side"`
}

type ProjectVersion struct {
	ID           string        `json:"id"`
	ProjectID    string        `json:"project_id"`
	Name         string        `json:"name"`
	VersionNum   string        `json:"version_number"`
	GameVersions []string      `json:"game_versions"`
	Loaders      []string      `json:"loaders"`
	Files        []VersionFile `json:"files"`
}

type VersionFile struct {
	Hashes   map[string]string `json:"hashes"`
	URL      string            `json:"url"`
	Filename string            `json:"filename"`
	Primary  bool              `json:"primary"`
	Size     int64             `json:"size"`
}

// SearchMods searches projects on Modrinth
func SearchMods(query string, gameVersion string, loader string, projectType string, limit int) (*models.ModrinthSearchResult, error) {
	if limit <= 0 {
		limit = 20
	}
	if projectType == "" {
		projectType = "mod"
	}

	var facets [][]string
	facets = append(facets, []string{fmt.Sprintf("project_type:%s", projectType)})
	if gameVersion != "" {
		facets = append(facets, []string{fmt.Sprintf("versions:%s", gameVersion)})
	}
	loader = strings.ToLower(strings.TrimSpace(loader))
	if loader != "" && loader != "vanilla" {
		facets = append(facets, []string{fmt.Sprintf("categories:%s", loader)})
	}

	facetsJSON, _ := json.Marshal(facets)

	params := url.Values{}
	params.Set("query", query)
	params.Set("limit", fmt.Sprintf("%d", limit))
	params.Set("facets", string(facetsJSON))

	reqURL := fmt.Sprintf("%s/search?%s", ModrinthAPIBase, params.Encode())

	client := &http.Client{Timeout: 15 * time.Second}
	req, _ := http.NewRequest("GET", reqURL, nil)
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lỗi kết nối Modrinth: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("không thể tìm trên Modrinth: HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var searchResp SearchResponse
	if err := json.Unmarshal(body, &searchResp); err != nil {
		return nil, err
	}

	result := &models.ModrinthSearchResult{
		TotalHits: searchResp.TotalHits,
	}

	for _, h := range searchResp.Hits {
		result.Hits = append(result.Hits, models.ModrinthProject{
			ProjectID:   h.ProjectID,
			Slug:        h.Slug,
			Title:       h.Title,
			Description: h.Description,
			IconURL:     h.IconURL,
			Author:      h.Author,
			Downloads:   h.Downloads,
			Follows:     h.Follows,
			Categories:  h.Categories,
			Versions:    h.Versions,
			ClientSide:  h.ClientSide,
			ServerSide:  h.ServerSide,
		})
	}

	return result, nil
}

// InstallMod installs a specific Modrinth mod into the instance's mods folder
func InstallMod(slugOrID, gameVersion, loader, instanceModsDir string) (string, error) {
	return installMod(&http.Client{Timeout: 5 * time.Minute}, ModrinthAPIBase, slugOrID, gameVersion, loader, instanceModsDir)
}

func installMod(client *http.Client, baseURL, slug, gameVersion, loader, modsDir string) (string, error) {
	loader = strings.ToLower(strings.TrimSpace(loader))
	if loader == "" || loader == "vanilla" {
		return "", fmt.Errorf("bản cài Vanilla cần mod loader. Hãy chọn bản cài Fabric, Forge hoặc NeoForge phù hợp với mod")
	}
	gameVersion = strings.TrimSpace(gameVersion)
	if gameVersion == "" {
		return "", fmt.Errorf("bản cài chưa có phiên bản Minecraft")
	}
	projectURL, err := projectEndpoint(baseURL, slug)
	if err != nil {
		return "", err
	}
	return installVersion(client, projectURL, gameVersion, loader, modsDir, ".jar")
}

// InstallPack downloads a version compatible with the selected Minecraft version.
// Shader loaders differ from mod loaders, so pack versions are filtered by game version.
func InstallPack(slug, gameVersion, projectType, instanceDir string) (string, error) {
	return installPack(&http.Client{Timeout: 5 * time.Minute}, ModrinthAPIBase, slug, gameVersion, projectType, instanceDir)
}

func installPack(client *http.Client, baseURL, slug, gameVersion, projectType, instanceDir string) (string, error) {
	var directory string
	switch projectType {
	case "shader":
		directory = "shaderpacks"
	case "resourcepack":
		directory = "resourcepacks"
	default:
		return "", fmt.Errorf("loại gói không được hỗ trợ: %s", projectType)
	}
	projectURL, err := projectEndpoint(baseURL, slug)
	if err != nil {
		return "", err
	}
	request, err := http.NewRequest("GET", projectURL, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	var project struct {
		ProjectType string `json:"project_type"`
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return "", fmt.Errorf("không thể đọc dự án Modrinth: HTTP %d", response.StatusCode)
	}
	err = json.NewDecoder(response.Body).Decode(&project)
	response.Body.Close()
	if err != nil {
		return "", err
	}
	if project.ProjectType != projectType {
		return "", fmt.Errorf("loại dự án không khớp với danh mục đã chọn")
	}

	return installVersion(client, projectURL, gameVersion, "", filepath.Join(instanceDir, directory), ".zip")
}

func projectEndpoint(baseURL, slug string) (string, error) {
	if slug == "" || strings.ContainsAny(slug, "/\\") || slug == "." || slug == ".." {
		return "", fmt.Errorf("mã dự án không hợp lệ")
	}
	return baseURL + "/project/" + url.PathEscape(slug), nil
}

func installVersion(client *http.Client, projectURL, gameVersion, loader, folder, ext string) (string, error) {
	params := url.Values{}
	versions, _ := json.Marshal([]string{gameVersion})
	params.Set("game_versions", string(versions))
	if loader != "" {
		loaders, _ := json.Marshal([]string{loader})
		params.Set("loaders", string(loaders))
	}
	request, err := http.NewRequest("GET", projectURL+"/version?"+params.Encode(), nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return "", fmt.Errorf("không thể đọc phiên bản: HTTP %d", response.StatusCode)
	}
	var results []ProjectVersion
	err = json.NewDecoder(response.Body).Decode(&results)
	response.Body.Close()
	if err != nil {
		return "", err
	}
	var selected *VersionFile
	matched := false
	for _, version := range results {
		if loader != "" && (!slices.Contains(version.Loaders, loader) || !slices.Contains(version.GameVersions, gameVersion)) {
			continue
		}
		matched = true
		for i := range version.Files {
			file := &version.Files[i]
			if strings.EqualFold(filepath.Ext(file.Filename), ext) && (selected == nil || file.Primary) {
				selected = file
				if file.Primary {
					break
				}
			}
		}
		if selected != nil {
			break
		}
	}
	if !matched {
		if loader != "" {
			return "", fmt.Errorf("mod chưa có bản cho Minecraft %s (%s)", gameVersion, loader)
		}
		return "", fmt.Errorf("không có phiên bản tương thích với Minecraft %s", gameVersion)
	}
	if selected == nil {
		return "", fmt.Errorf("phiên bản tương thích không có tệp %s để cài", ext)
	}
	if !filepath.IsLocal(selected.Filename) || filepath.Base(selected.Filename) != selected.Filename || strings.ContainsAny(selected.Filename, "/\\:") {
		return "", fmt.Errorf("tên tệp không hợp lệ")
	}
	if err := os.MkdirAll(folder, 0755); err != nil {
		return "", err
	}
	request, err = http.NewRequest("GET", selected.URL, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err = client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("tải tệp thất bại: HTTP %d", response.StatusCode)
	}
	temp, err := os.CreateTemp(folder, ".cam-download-*")
	if err != nil {
		return "", err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	hash := sha512.New()
	written, copyErr := io.Copy(io.MultiWriter(temp, hash), response.Body)
	closeErr := temp.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if selected.Size > 0 && written != selected.Size {
		return "", fmt.Errorf("tệp tải về không đủ dữ liệu")
	}
	if expected := selected.Hashes["sha512"]; expected != "" && !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), expected) {
		return "", fmt.Errorf("tệp tải về không khớp mã kiểm tra")
	}
	dest := filepath.Join(folder, selected.Filename)
	if err := os.Rename(tempPath, dest); err != nil {
		return "", err
	}
	return selected.Filename, nil
}

// TiCaFPSBoostMods defines the elite performance optimization bundle
var TiCaFPSBoostMods = []string{
	"sodium",          // Core modern graphics engine (300%+ FPS boost)
	"iris",            // Shaders loader compatible with Sodium
	"lithium",         // Game physics and chunk tick optimizer
	"ferrite-core",    // Reduces memory usage by up to 50%
	"immediatelyfast", // Optimizes HUD, text rendering, and immediate mode graphics
	"entityculling",   // Skips rendering tiles and entities hidden behind walls
}

// InstallFPSBoostPack installs all 6 performance mods at once
func InstallFPSBoostPack(gameVersion, loader, instanceModsDir string) ([]string, []string) {
	var installed []string
	var failed []string

	for _, slug := range TiCaFPSBoostMods {
		filename, err := InstallMod(slug, gameVersion, loader, instanceModsDir)
		if err == nil {
			installed = append(installed, filename)
		} else {
			failed = append(failed, fmt.Sprintf("%s (%v)", slug, err))
		}
	}

	return installed, failed
}
