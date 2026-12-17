package converter

import (
	"path/filepath"
	"strings"
)

// FileType represents the detected type of an audio file based on prefix.
type FileType struct {
	Prefix      string  `json:"prefix"`
	Label       string  `json:"label"`
	TargetDB    float64 `json:"targetDb"`
	Description string  `json:"description"`
}

// prefixList is the ordered list of known filename prefixes.
var prefixList = []FileType{
	{Prefix: "aa_", Label: "auto_attendant", TargetDB: -6, Description: "Auto Attendant"},
	{Prefix: "mbx_", Label: "mailbox_greeting", TargetDB: -6, Description: "Mailbox Greeting"},
	{Prefix: "moh_", Label: "hold_music", TargetDB: -20, Description: "Hold Music"},
	{Prefix: "bicom_", Label: "bicom_greeting", TargetDB: -12, Description: "Bicom Greeting"},
	{Prefix: "yealink_", Label: "yealink_ringtone", TargetDB: -6, Description: "Yealink Ringtone"},
}

// DefaultFileType is used when no recognized prefix is found.
var DefaultFileType = FileType{
	Prefix:      "",
	Label:       "unknown",
	TargetDB:    -6,
	Description: "Unknown Type",
}

// DetectPrefix identifies the file type based on its filename prefix.
func DetectPrefix(filename string) FileType {
	lower := strings.ToLower(filepath.Base(filename))
	for _, ft := range prefixList {
		if strings.HasPrefix(lower, ft.Prefix) {
			return ft
		}
	}
	return DefaultFileType
}

// LookupPrefix returns the file type for an exact prefix key such as "moh_".
func LookupPrefix(prefix string) (FileType, bool) {
	for _, ft := range prefixList {
		if ft.Prefix == prefix {
			return ft, true
		}
	}
	return FileType{}, false
}

// GetAllPrefixes returns all known prefix configurations in display order.
func GetAllPrefixes() []FileType {
	return append([]FileType(nil), prefixList...)
}
