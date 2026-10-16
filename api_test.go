package main

import (
	"fmt"
	"testing"
)

func TestMatchGPUWorkstationCategory(t *testing.T) {
	products := []ProductMeta{
		{ProductTypeID: 7, ProductSeriesID: 119, ProductFamilyID: 1112, OperatingSystemID: 135, ProductNameMeta: "RTX-Series | NVIDIA RTX PRO 4000 Blackwell | Windows 11"},
		{ProductTypeID: 3, ProductSeriesID: 132, ProductFamilyID: 1093, OperatingSystemID: 135, ProductNameMeta: "NVIDIA RTX PRO Series | NVIDIA RTX PRO 4000 Blackwell SFF Edition | Windows 11"},
		{ProductTypeID: 3, ProductSeriesID: 134, ProductFamilyID: 1084, OperatingSystemID: 135, ProductNameMeta: "NVIDIA RTX PRO Series (Notebooks) | NVIDIA RTX PRO 4000 Blackwell Laptop GPU | Windows 11"},
		{ProductTypeID: 3, ProductSeriesID: 132, ProductFamilyID: 1083, OperatingSystemID: 57, ProductNameMeta: "NVIDIA RTX PRO Series | NVIDIA RTX PRO 4000 Blackwell | Windows 10 64-bit"},
		{ProductTypeID: float64(3), ProductSeriesID: 132, ProductFamilyID: 1083, OperatingSystemID: 135, ProductNameMeta: "NVIDIA RTX PRO Series | NVIDIA RTX PRO 4000 Blackwell | Windows 11"},
	}
	// Metadata comes from a map, so selection must not depend on iteration order.
	for i := 0; i < len(products); i++ {
		got, err := MatchGPU("NVIDIA RTX PRO 4000 Blackwell", products)
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(got.ProductFamilyID) != "1083" || fmt.Sprint(got.OperatingSystemID) != "135" {
			t.Fatalf("incorrect match: %+v", got)
		}
		products = append(products[1:], products[0])
	}
	got, err := MatchGPU("NVIDIA RTX PRO 4000 Blackwell SFF Edition", products)
	if err != nil || fmt.Sprint(got.ProductFamilyID) != "1093" {
		t.Fatalf("SFF match = %+v, %v", got, err)
	}
}

func TestMatchGPURejectsWrongOrAmbiguousModels(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		products []ProductMeta
	}{
		{"data center only", "RTX PRO 4000 Blackwell", []ProductMeta{{ProductTypeID: 7, ProductNameMeta: "RTX-Series | NVIDIA RTX PRO 4000 Blackwell | Windows 11"}}},
		{"legacy metadata", "RTX PRO 4000 Blackwell", []ProductMeta{{ProductNameMeta: "RTX-Series | NVIDIA RTX PRO 4000 Blackwell | Windows 11"}}},
		{"empty model", "NVIDIA", []ProductMeta{{ProductTypeID: 3, ProductNameMeta: "NVIDIA RTX PRO Series | NVIDIA RTX PRO 4000 Blackwell | Windows 11"}}},
		{"number substring", "RTX A400", []ProductMeta{{ProductTypeID: 3, ProductNameMeta: "NVIDIA RTX Series | NVIDIA RTX A4000 | Windows 11"}}},
		{"series keyword", "RTX PRO 4000 Blackwell", []ProductMeta{{ProductTypeID: 3, ProductNameMeta: "NVIDIA RTX PRO Series | NVIDIA RTX 4000 Blackwell | Windows 11"}}},
		{"ambiguous variants", "RTX PRO 4000", []ProductMeta{
			{ProductTypeID: 3, ProductFamilyID: 1083, ProductNameMeta: "NVIDIA RTX PRO Series | NVIDIA RTX PRO 4000 Blackwell | Windows 11"},
			{ProductTypeID: 3, ProductFamilyID: 1093, ProductNameMeta: "NVIDIA RTX PRO Series | NVIDIA RTX PRO 4000 Blackwell SFF Edition | Windows 11"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := MatchGPU(tc.raw, tc.products); err == nil {
				t.Fatalf("expected a matching error, got %+v", got)
			}
		})
	}
}

func TestMatchGPUExistingNames(t *testing.T) {
	for _, tc := range []struct {
		raw, meta string
		category  int
	}{
		{"RTX 4000 Ada", "NVIDIA RTX Series | NVIDIA RTX 4000 Ada Generation | Windows 11", 3},
		{"NVIDIA Quadro P2000", "Quadro Series | Quadro P2000 | Windows 10 64-bit", 3},
		{"NVIDIA GeForce RTX 4090", "GeForce RTX 40 Series | GeForce RTX 4090 | Windows 11", 1},
		{"RTX 4090", "GeForce RTX 40 Series | GeForce RTX 4090 | Windows 11", 1},
	} {
		if _, err := MatchGPU(tc.raw, []ProductMeta{{ProductTypeID: tc.category, ProductNameMeta: tc.meta}}); err != nil {
			t.Errorf("%s: %v", tc.raw, err)
		}
	}
}

func TestMatchGPULaptopVariants(t *testing.T) {
	products := []ProductMeta{
		{ProductTypeID: 1, ProductSeriesID: 127, ProductFamilyID: 1047, OperatingSystemID: 135, ProductNameMeta: "GeForce RTX 40 Series | GeForce RTX 4090 | Windows 11"},
		{ProductTypeID: 1, ProductSeriesID: 128, ProductFamilyID: 1055, OperatingSystemID: 135, ProductNameMeta: "GeForce RTX 40 Series (Notebooks) | GeForce RTX 4090 Laptop GPU | Windows 11"},
		{ProductTypeID: 3, ProductSeriesID: 132, ProductFamilyID: 1083, OperatingSystemID: 135, ProductNameMeta: "NVIDIA RTX PRO Series | NVIDIA RTX PRO 4000 Blackwell | Windows 11"},
		{ProductTypeID: 3, ProductSeriesID: 134, ProductFamilyID: 1084, OperatingSystemID: 135, ProductNameMeta: "NVIDIA RTX PRO Series (Notebooks) | NVIDIA RTX PRO 4000 Blackwell Laptop GPU | Windows 11"},
	}

	// Desktop search should match desktop product, not notebook
	gotDesktop, err := MatchGPU("RTX 4090", products)
	if err != nil {
		t.Fatalf("RTX 4090 match failed: %v", err)
	}
	if fmt.Sprint(gotDesktop.ProductFamilyID) != "1047" {
		t.Fatalf("expected desktop 1047, got %+v", gotDesktop)
	}

	// Laptop search should match notebook product, not desktop
	for _, laptopName := range []string{
		"RTX 4090 Laptop GPU",
		"NVIDIA GeForce RTX 4090 Laptop GPU",
		"RTX 4090 Laptop",
	} {
		gotLaptop, err := MatchGPU(laptopName, products)
		if err != nil {
			t.Fatalf("%s match failed: %v", laptopName, err)
		}
		if fmt.Sprint(gotLaptop.ProductFamilyID) != "1055" {
			t.Fatalf("%s expected laptop 1055, got %+v", laptopName, gotLaptop)
		}
	}

	// Workstation laptop search should match workstation laptop product
	gotWsLaptop, err := MatchGPU("NVIDIA RTX PRO 4000 Blackwell Laptop GPU", products)
	if err != nil {
		t.Fatalf("workstation laptop match failed: %v", err)
	}
	if fmt.Sprint(gotWsLaptop.ProductFamilyID) != "1084" {
		t.Fatalf("expected workstation laptop 1084, got %+v", gotWsLaptop)
	}
}

func TestMatchGPUMaxQVariants(t *testing.T) {
	products := []ProductMeta{
		{ProductTypeID: 1, ProductSeriesID: 121, ProductFamilyID: 1001, OperatingSystemID: 135, ProductNameMeta: "GeForce RTX 20 Series | GeForce RTX 2070 | Windows 11"},
		{ProductTypeID: 1, ProductSeriesID: 122, ProductFamilyID: 1002, OperatingSystemID: 135, ProductNameMeta: "GeForce RTX 20 Series (Notebooks) | GeForce RTX 2070 | Windows 11"},
		{ProductTypeID: 1, ProductSeriesID: 125, ProductFamilyID: 1020, OperatingSystemID: 135, ProductNameMeta: "GeForce GTX 16 Series (Notebooks) | GeForce GTX 1660 Ti with Max-Q Design | Windows 11"},
	}

	cases := []struct {
		input        string
		wantFamilyID string
	}{
		{"RTX 2070 with Max-Q Design", "1002"},
		{"NVIDIA GeForce RTX 2070 with Max-Q Design", "1002"},
		{"RTX 2070 (Max-Q)", "1002"},
		{"RTX 2070 Max-Q", "1002"},
		{"RTX 2070 MaxQ", "1002"},
		{"GeForce GTX 1660 Ti with Max-Q Design", "1020"},
		{"GTX 1660 Ti Max-Q", "1020"},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			got, err := MatchGPU(tc.input, products)
			if err != nil {
				t.Fatalf("expected match for %q, got error: %v", tc.input, err)
			}
			if fmt.Sprint(got.ProductFamilyID) != tc.wantFamilyID {
				t.Fatalf("for %q, expected family ID %s, got %+v", tc.input, tc.wantFamilyID, got)
			}
		})
	}
}

