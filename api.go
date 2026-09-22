package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	nvidiaMetaURL = "https://gfwsl.geforce.com/nvidia_web_services/controller.php?com.nvidia.services.Drivers.getMenuArrayProductOperatingSystemMetaData/"
	nvidiaAjaxURL = "https://gfwsl.geforce.com/services_toolkit/services/com/nvidia/services/AjaxDriverService.php?func=DriverManualLookup"
)

// FetchMetadata retrieves or loads cached product metadata from NVIDIA
func FetchMetadata() ([]ProductMeta, error) {
	cachePath := filepath.Join(os.TempDir(), "nvidia_meta_cache.json")

	// Try reading fresh cache (valid for 24 hours)
	if fi, err := os.Stat(cachePath); err == nil {
		if time.Since(fi.ModTime()) < 24*time.Hour {
			data, err := os.ReadFile(cachePath)
			if err == nil {
				var list []ProductMeta
				if err := json.Unmarshal(data, &list); err == nil && len(list) > 0 {
					return list, nil
				}
			}
		}
	}

	// Fetch directly from NVIDIA official endpoint
	client := &http.Client{Timeout: 15 * time.Second}
	payload := `{"pt":"0","pst":"0","d2":"0","d4":"0","d5":"0","driverType":"all","sa":"1"}`
	fullURL := nvidiaMetaURL + url.QueryEscape(payload)

	req, err := http.NewRequest("GET", fullURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to NVIDIA metadata service: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var root struct {
		ProductNames map[string]json.RawMessage `json:"ProductNames"`
	}
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("failed to parse NVIDIA metadata JSON: %w", err)
	}

	var products []ProductMeta
	for _, raw := range root.ProductNames {
		var p ProductMeta
		if err := json.Unmarshal(raw, &p); err == nil && p.ProductSeriesID != nil {
			products = append(products, p)
		}
	}

	if len(products) > 0 {
		cacheBytes, _ := json.Marshal(products)
		_ = os.WriteFile(cachePath, cacheBytes, 0644)
	}

	return products, nil
}

// MatchGPU matches a local GPU name against the NVIDIA product database
func MatchGPU(rawName string, products []ProductMeta) (*ProductMeta, error) {
	clean := regexp.MustCompile(`(?i)(nvidia|geforce|graphics|display|adapter)`).ReplaceAllString(rawName, "")
	words := strings.Fields(clean)

	var primaryCandidates []ProductMeta
	var secondaryCandidates []ProductMeta

	for _, p := range products {
		nameLower := strings.ToLower(p.ProductNameMeta)

		// Filter out laptop/notebook variants for industrial desktop workstations
		if strings.Contains(nameLower, "notebook") || strings.Contains(nameLower, "laptop") {
			continue
		}

		// Ensure target OS is Windows 10/11 64-bit
		if !strings.Contains(nameLower, "windows 11") && !strings.Contains(nameLower, "windows 10 64-bit") {
			continue
		}

		// Check keyword matches
		allMatch := true
		for _, w := range words {
			if !strings.Contains(nameLower, strings.ToLower(w)) {
				allMatch = false
				break
			}
		}

		if allMatch {
			// Prioritize desktop workstation / full series match
			if strings.Contains(nameLower, "windows 11") {
				primaryCandidates = append(primaryCandidates, p)
			} else {
				secondaryCandidates = append(secondaryCandidates, p)
			}
		}
	}

	if len(primaryCandidates) > 0 {
		return &primaryCandidates[0], nil
	}
	if len(secondaryCandidates) > 0 {
		return &secondaryCandidates[0], nil
	}

	return nil, fmt.Errorf("could not match GPU '%s' with official NVIDIA database", rawName)
}

// QueryDriver retrieves download details for a matched product
func QueryDriver(meta *ProductMeta) (*DriverInfo, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	queryURL := fmt.Sprintf("%s&psid=%v&pfid=%v&osID=%v&languageCode=1033&beta=0&isWHQL=1&dch=1",
		nvidiaAjaxURL, meta.ProductSeriesID, meta.ProductFamilyID, meta.OperatingSystemID)

	req, err := http.NewRequest("GET", queryURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to query driver API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var ajax struct {
		Success string `json:"Success"`
		IDS     []struct {
			DownloadInfo struct {
				Success             string `json:"Success"`
				Version             string `json:"Version"`
				Name                string `json:"Name"`
				DownloadURL         string `json:"DownloadURL"`
				DownloadURLFileSize string `json:"DownloadURLFileSize"`
				ReleaseDateTime     string `json:"ReleaseDateTime"`
				DetailsURL          string `json:"DetailsURL"`
			} `json:"downloadInfo"`
		} `json:"IDS"`
	}

	if err := json.Unmarshal(body, &ajax); err != nil {
		return nil, fmt.Errorf("failed to parse driver response: %w", err)
	}

	if len(ajax.IDS) == 0 || ajax.IDS[0].DownloadInfo.Success != "1" {
		return nil, fmt.Errorf("no official WHQL DCH driver found for this GPU model")
	}

	rawInfo := ajax.IDS[0].DownloadInfo
	nameDecoded, _ := url.QueryUnescape(rawInfo.Name)

	isPro := strings.Contains(strings.ToLower(meta.ProductNameMeta), "rtx") &&
		(strings.Contains(strings.ToLower(meta.ProductNameMeta), "pro") ||
			strings.Contains(strings.ToLower(meta.ProductNameMeta), "quadro") ||
			strings.Contains(strings.ToLower(meta.ProductNameMeta), "ada generation") ||
			strings.Contains(strings.ToLower(meta.ProductNameMeta), "rtx a"))

	return &DriverInfo{
		Version:       rawInfo.Version,
		Name:          nameDecoded,
		DownloadURL:   rawInfo.DownloadURL,
		FileSize:      rawInfo.DownloadURLFileSize,
		ReleaseDate:   rawInfo.ReleaseDateTime,
		DetailsURL:    rawInfo.DetailsURL,
		IsQuadroOrPro: isPro,
	}, nil
}
