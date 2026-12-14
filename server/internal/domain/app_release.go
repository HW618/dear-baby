package domain

import (
	"strconv"
	"strings"
	"time"
)

const (
	AppReleasePlatformAndroid = "android"
	AppReleasePlatformIOS     = "ios"
	AppReleaseChannelStable   = "stable"

	SettingAppUpdatePolicy = "app_update.policy"

	ErrCodeAppReleaseInvalidPlatform = "INVALID_PLATFORM"
	ErrCodeAppReleaseInvalidAPK      = "INVALID_APK"
	ErrCodeAppReleaseInvalidMeta     = "INVALID_RELEASE_METADATA"
	ErrCodeAppReleaseNotFound        = "RELEASE_NOT_FOUND"
	ErrCodeAppReleaseFileNotFound    = "RELEASE_FILE_NOT_FOUND"
	ErrCodeAppReleaseVersionExists   = "RELEASE_VERSION_EXISTS"
	ErrCodeAppReleaseIsCurrent       = "RELEASE_IS_CURRENT"
	ErrCodeAppReleasePayloadTooLarge = "RELEASE_UPLOAD_TOO_LARGE"
	ErrCodeAppReleaseStorage         = "RELEASE_STORAGE_UNAVAILABLE"
	ErrCodeAppReleaseRange           = "RANGE_NOT_SATISFIABLE"
)

// AppUpdatePolicy is the persisted platform_settings['app_update.policy'] document.
type AppUpdatePolicy struct {
	MinSupportedVersion string `json:"min_supported_version"`
	DownloadEnabled     bool   `json:"download_enabled"`
	IOSStoreURL         string `json:"ios_store_url"`
	Retention           int    `json:"retention"`
}

func DefaultAppUpdatePolicy() AppUpdatePolicy {
	return AppUpdatePolicy{
		MinSupportedVersion: "1.3.0",
		DownloadEnabled:     true,
		Retention:           5,
	}
}

type AppRelease struct {
	ID              string     `json:"id"`
	Platform        string     `json:"platform"`
	Channel         string     `json:"channel"`
	Version         string     `json:"version"`
	BuildNumber     int64      `json:"build_number"`
	ReleaseNotes    string     `json:"release_notes"`
	FileName        string     `json:"file_name,omitempty"`
	SizeBytes       int64      `json:"size_bytes,omitempty"`
	SHA256          string     `json:"sha256,omitempty"`
	StorageObjectID string     `json:"-"`
	ExternalURL     string     `json:"external_url,omitempty"`
	IsCurrent       bool       `json:"is_current"`
	PublishedAt     *time.Time `json:"published_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	CreatedBy       *string    `json:"created_by,omitempty"`
}

type AppReleaseInfo struct {
	ID           string `json:"id"`
	Version      string `json:"version"`
	BuildNumber  int64  `json:"build_number"`
	SizeBytes    int64  `json:"size_bytes,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	ReleaseNotes string `json:"release_notes"`
	PublishedAt  string `json:"published_at"`
	DownloadURL  string `json:"download_url,omitempty"`
	ExternalURL  string `json:"external_url,omitempty"`
}

type AppReleaseStatus struct {
	Platform            string          `json:"platform"`
	Channel             string          `json:"channel"`
	MinSupportedVersion string          `json:"min_supported_version"`
	Mandatory           bool            `json:"mandatory"`
	UpdateAvailable     bool            `json:"update_available"`
	Latest              *AppReleaseInfo `json:"latest"`
}

type AppReleaseListResponse struct {
	Items  []AppRelease    `json:"items"`
	Policy AppUpdatePolicy `json:"policy"`
}

// CompareSemver compares leading dotted numeric versions. Build metadata and
// pre-release suffixes are ignored; missing segments count as zero.
func CompareSemver(a, b string) int {
	parse := func(raw string) []int {
		core := strings.TrimSpace(raw)
		core = strings.TrimPrefix(core, "v")
		core = strings.TrimPrefix(core, "V")
		core = strings.SplitN(core, "-", 2)[0]
		core = strings.SplitN(core, "+", 2)[0]
		parts := strings.Split(core, ".")
		out := make([]int, 0, len(parts))
		for _, p := range parts {
			n, _ := strconv.Atoi(strings.TrimSpace(p))
			out = append(out, n)
		}
		return out
	}
	left, right := parse(a), parse(b)
	n := len(left)
	if len(right) > n {
		n = len(right)
	}
	for i := 0; i < n; i++ {
		var l, r int
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		if l != r {
			if l > r {
				return 1
			}
			return -1
		}
	}
	return 0
}

// CompareReleaseUpdate returns >0 when the candidate release is newer than the
// client. The Android versionCode (build number) is authoritative.
func CompareReleaseUpdate(candidateVersion string, candidateBuild int64, currentVersion string, currentBuild int64) int {
	if candidateBuild != currentBuild {
		if candidateBuild > currentBuild {
			return 1
		}
		return -1
	}
	return CompareSemver(candidateVersion, currentVersion)
}
