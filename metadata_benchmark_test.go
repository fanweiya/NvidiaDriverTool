package main

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

func officialMetadataFixture(b testing.TB) ([]ProductMeta, string) {
	b.Helper()
	path := os.Getenv("NVIDIA_METADATA_FIXTURE")
	if path == "" {
		b.Skip("设置 NVIDIA_METADATA_FIXTURE，使用 NVIDIA 官方实际响应进行基准测量")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	products, err := parseMetadata(data)
	if err != nil {
		b.Fatal(err)
	}
	b.Logf("实际产品记录: %d", len(products))
	return products, fmt.Sprintf("%x", sha256.Sum256(data))
}

func TestOfficialProductDecisions(t *testing.T) {
	products, inputHash := officialMetadataFixture(t)
	names := make(map[string]bool)
	for _, p := range products {
		parts := strings.Split(p.ProductNameMeta, "|")
		if len(parts) != 3 {
			t.Fatalf("产品字段无法识别: %q", p.ProductNameMeta)
		}
		names[strings.TrimSpace(parts[1])] = true
	}
	digest := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(names)) {
		p, err := MatchGPU(name, products)
		if err != nil {
			fmt.Fprintln(digest, name, err)
			continue
		}
		if p == nil || p.ProductFamilyID == nil || p.ProductSeriesID == nil || p.OperatingSystemID == nil {
			t.Fatalf("产品选择缺少驱动查询参数: %q %+v", name, p)
		}
		if id := fmt.Sprint(p.OperatingSystemID); id != "57" && id != "135" {
			t.Fatalf("不兼容 Windows x64 的驱动: %+v", p)
		}
		fmt.Fprintln(digest, name, p.ProductTypeID, p.ProductSeriesID, p.ProductFamilyID, p.OperatingSystemID)
	}
	got := fmt.Sprintf("%x", digest.Sum(nil))
	t.Logf("型号数=%d 匹配结果 SHA256=%s", len(names), got)
	t.Logf("官方数据 SHA256=%s", inputHash)
	if inputHash == "6177aab62a31b1c99beebdb2e52391528b88dec2399571775cddbbf558a62507" &&
		got != "493d29090fef68b58ce9ecdd5d8241f91aeabbe757939576b42def80b5603054" {
		t.Fatal("同一份 NVIDIA 产品数据的型号、驱动查询参数或匹配错误发生变化")
	}
}

func TestOfficialWindowsArchitecture(t *testing.T) {
	// NVIDIA 官方 ProductNames 中编号 7717 与 7718 的完整匹配字段。
	const model = "NVIDIA RTX PRO 4000 Blackwell"
	pro := []ProductMeta{
		{ProductTypeID: 3, ProductSeriesID: 132, ProductFamilyID: 1083, OperatingSystemID: 135, ProductNameMeta: "NVIDIA RTX PRO Series | NVIDIA RTX PRO 4000 Blackwell | Windows 11"},
		{ProductTypeID: 3, ProductSeriesID: 132, ProductFamilyID: 1083, OperatingSystemID: 173, ProductNameMeta: "NVIDIA RTX PRO Series | NVIDIA RTX PRO 4000 Blackwell | Windows 11 (ARM)"},
	}
	for range 2 {
		got, err := MatchGPU(model, pro)
		if err != nil || fmt.Sprint(got.OperatingSystemID) != "135" {
			t.Fatalf("Windows x64 驱动匹配错误: %+v %v", got, err)
		}
		slices.Reverse(pro)
	}
}

func BenchmarkMatchGPUOfficialMetadata(b *testing.B) {
	products, _ := officialMetadataFixture(b)
	for _, name := range []string{"NVIDIA GeForce RTX 4090", "NVIDIA RTX PRO 4000 Blackwell"} {
		b.Run(name, func(b *testing.B) {
			if _, err := MatchGPU(name, products); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, err := MatchGPU(name, products); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
