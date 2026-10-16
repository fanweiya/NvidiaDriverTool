package main

import (
	"encoding/json"
	"fmt"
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
	return FetchMetadataWithLog(nil)
}

func FetchMetadataWithLog(log NetworkLog) ([]ProductMeta, error) {
	// v2 preserves ProductTypeID; old caches cannot distinguish workstation and data center entries.
	cachePath := filepath.Join(os.TempDir(), "nvidia_meta_cache_v2.json")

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
	client := newNvidiaClient(45 * time.Second)
	defer client.CloseIdleConnections()
	payload := `{"pt":"0","pst":"0","d2":"0","d4":"0","d5":"0","driverType":"all","sa":"1"}`
	body, err := fetchJSON(client, nvidiaMetaURL+url.QueryEscape(payload), log)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch NVIDIA metadata: %w", err)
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
	} else {
		return nil, fmt.Errorf("NVIDIA metadata service returned an empty product database")
	}

	return products, nil
}

// isMobileGPU checks if a GPU name or metadata label indicates a mobile/laptop device.
func isMobileGPU(name string) bool {
	lower := strings.ToLower(name)
	return strings.Contains(lower, "laptop") ||
		strings.Contains(lower, "notebook") ||
		strings.Contains(lower, "mobile") ||
		strings.Contains(lower, "max-q") ||
		strings.Contains(lower, "maxq")
}

// MatchGPU matches a local GPU name against the NVIDIA product database
func MatchGPU(rawName string, products []ProductMeta) (*ProductMeta, error) {
	clean := normalizeGPUName(rawName)
	if clean == "" {
		return nil, fmt.Errorf("empty GPU model")
	}
	workstation := !strings.Contains(strings.ToLower(rawName), "geforce") &&
		(strings.Contains(clean, "rtx") || strings.Contains(clean, "quadro")) &&
		!strings.Contains(clean, "server")

	targetIsMobile := isMobileGPU(rawName)

	matchPass := func(allowMobileFallback bool) (*ProductMeta, error) {
		var best *ProductMeta
		bestScore := -1
		ambiguous := false

		for i := range products {
			p := &products[i]
			nameLower := strings.ToLower(p.ProductNameMeta)
			parts := strings.Split(p.ProductNameMeta, "|")
			if len(parts) != 3 {
				continue
			}
			// Desktop RTX/Quadro searches must use the workstation category, not Data Center.
			if workstation && fmt.Sprint(p.ProductTypeID) != "3" && fmt.Sprint(p.ProductTypeID) != "1" {
				continue
			}

			// Match hardware form factor: mobile vs desktop.
			pIsMobile := isMobileGPU(nameLower)
			if targetIsMobile && !pIsMobile {
				continue
			}
			if !targetIsMobile && pIsMobile && !allowMobileFallback {
				continue
			}

			// Ensure target OS is Windows 10/11 64-bit
			if !strings.Contains(nameLower, "windows 11") && !strings.Contains(nameLower, "windows 10 64-bit") {
				continue
			}

			// Match only the model segment, with token boundaries, not the series label.
			model := normalizeGPUName(parts[1])
			if model != clean && !strings.HasPrefix(model, clean+" ") {
				continue
			}
			score := 0
			if model == clean {
				score += 10
			}
			if strings.Contains(nameLower, "windows 11") {
				score++
			}
			if score > bestScore {
				best, bestScore, ambiguous = p, score, false
			} else if score == bestScore && (fmt.Sprint(p.ProductFamilyID) != fmt.Sprint(best.ProductFamilyID) ||
				fmt.Sprint(p.ProductSeriesID) != fmt.Sprint(best.ProductSeriesID)) {
				ambiguous = true
			}
		}

		if ambiguous {
			return nil, fmt.Errorf("multiple NVIDIA models match '%s'; specify the full GPU model", rawName)
		}
		return best, nil
	}

	best, err := matchPass(false)
	if err != nil {
		return nil, err
	}
	if best == nil && !targetIsMobile {
		best, err = matchPass(true)
		if err != nil {
			return nil, err
		}
	}
	if best != nil {
		return best, nil
	}

	return nil, fmt.Errorf("could not match GPU '%s' with official NVIDIA database", rawName)
}

// reStripGPU and reStripMaxQ are compiled once at package init rather than on every call.
var (
	reStripGPU  = regexp.MustCompile(`(?i)\b(nvidia|geforce|graphics|display|adapter)\b`)
	reStripMaxQ = regexp.MustCompile(`(?i)(?:\bwith\s+)?(?:\(\s*)?\bmax-?q\b(?:\s+design)?(?:\s*\))?`)
)

func normalizeGPUName(name string) string {
	name = reStripGPU.ReplaceAllString(name, " ")
	name = reStripMaxQ.ReplaceAllString(name, " ")
	return strings.Join(strings.Fields(strings.ToLower(name)), " ")
}

// QueryDriver retrieves download details for a matched product
func QueryDriver(meta *ProductMeta) (*DriverInfo, error) {
	return QueryDriverWithLog(meta, nil)
}

func QueryDriverWithLog(meta *ProductMeta, log NetworkLog) (*DriverInfo, error) {
	client := newNvidiaClient(45 * time.Second)
	defer client.CloseIdleConnections()
	return queryDriver(meta, client, log)
}

func driverQueryURL(meta *ProductMeta) string {
	query := url.Values{
		"psid": {fmt.Sprint(meta.ProductSeriesID)}, "pfid": {fmt.Sprint(meta.ProductFamilyID)},
		"osID": {fmt.Sprint(meta.OperatingSystemID)}, "languageCode": {"1033"},
		"beta": {"0"}, "isWHQL": {"1"}, "dch": {"1"},
	}
	if fmt.Sprint(meta.ProductTypeID) == "1" {
		// Match the official Studio search; isWHQL=1 excludes Studio results in this API.
		query.Set("isWHQL", "0")
		query.Set("upCRD", "1")
	}
	return nvidiaAjaxURL + "&" + query.Encode()
}

func queryDriver(meta *ProductMeta, client *http.Client, log ...NetworkLog) (*DriverInfo, error) {
	if meta == nil {
		return nil, fmt.Errorf("missing NVIDIA product metadata")
	}
	queryURL := driverQueryURL(meta)

	body, err := fetchJSON(client, queryURL, log...)
	if err != nil {
		return nil, fmt.Errorf("failed to query NVIDIA driver: %w", err)
	}

	var ajax struct {
		Success string `json:"Success"`
		IDS     []struct {
			DownloadInfo struct {
				Success             string `json:"Success"`
				IsCRD               string `json:"IsCRD"`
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
		return nil, fmt.Errorf("no official driver found for the selected GPU and driver branch")
	}

	rawInfo := ajax.IDS[0].DownloadInfo
	if fmt.Sprint(meta.ProductTypeID) == "1" && rawInfo.IsCRD != "1" {
		return nil, fmt.Errorf("NVIDIA returned a non-Studio driver for a Studio request")
	}
	nameDecoded, _ := url.QueryUnescape(rawInfo.Name)

	isPro := fmt.Sprint(meta.ProductTypeID) == "3"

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
