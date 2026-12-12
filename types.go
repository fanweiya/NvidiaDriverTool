package main

// LocalGPUInfo stores information about the locally detected GPU and driver status
type LocalGPUInfo struct {
	Name          string
	DriverVersion string
	Source        string
	NeedsUpgrade  bool
	BaselineCUDA  string
}

// ProductMeta represents an entry in the NVIDIA official product database
type ProductMeta struct {
	ProductTypeID     interface{} `json:"ProductTypeID"`
	ProductSeriesID   interface{} `json:"ProductSeriesID"`
	ProductFamilyID   interface{} `json:"ProductFamilyID"`
	OperatingSystemID interface{} `json:"OperatingSystemID"`
	ProductNameMeta   string      `json:"ProductNameMeta"`
}

// DriverInfo holds resolved driver download details
type DriverInfo struct {
	Version       string
	Name          string
	DownloadURL   string
	FileSize      string
	ReleaseDate   string
	DetailsURL    string
	IsQuadroOrPro bool
}

// DeployOptions holds user settings for download and deployment
type DeployOptions struct {
	CleanInstall bool
	ApplyTDR     bool
	PreferStudio bool
}
