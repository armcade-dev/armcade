package systems

import (
	"archive/zip"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Switch system files.
const (
	SwitchProdKeys  FileKind = "switch.prod_keys"
	SwitchTitleKeys FileKind = "switch.title_keys"
	SwitchFirmware  FileKind = "switch.firmware"
)

const (
	maxKeysFileSize  = 64 << 10 // key files are a few KB; anything bigger is not one
	minFirmwareFiles = 20       // a firmware dump holds hundreds of NCAs; a game folder a handful
)

var (
	keyLine      = regexp.MustCompile(`^([a-z0-9_]+) *= *[0-9a-fA-F]+$`)
	titleKeyLine = regexp.MustCompile(`^[0-9a-fA-F]{32} *= *[0-9a-fA-F]{32}$`)
)

// FindSystemFiles finds prod.keys and title.keys (by content) and firmware (by its many NCAs): a folder, or a zip
// as firmware dumps are often shared. Zips count only when there is no folder, which needs no extracting.
func (Switch) FindSystemFiles(dir string) ([]SystemFile, error) {
	var found, zips []SystemFile
	ncas := map[string]int{} // folder → number of NCA files
	err := walkFiles(dir, func(path string, info fs.FileInfo) {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".nca":
			ncas[filepath.Dir(path)]++
		case ".zip":
			if isFirmwareZip(path) {
				zips = append(zips, SystemFile{System: SwitchID, Kind: SwitchFirmware, Path: path})
			}
		default:
			if kind, ok := keysKind(path, info); ok {
				found = append(found, SystemFile{System: SwitchID, Kind: kind, Path: path})
			}
		}
	})
	folders := 0
	for folder, n := range ncas {
		if n >= minFirmwareFiles {
			found = append(found, SystemFile{System: SwitchID, Kind: SwitchFirmware, Path: folder})
			folders++
		}
	}
	if folders == 0 {
		found = append(found, zips...)
	}
	return found, err
}

// isFirmwareZip tells whether a zip holds a firmware dump. Only its central directory is read.
func isFirmwareZip(path string) bool {
	r, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer func() { _ = r.Close() }() // read only
	n := 0
	for _, f := range r.File {
		if strings.EqualFold(filepath.Ext(f.Name), ".nca") {
			n++
		}
	}
	return n >= minFirmwareFiles
}

// keysKind tells whether the file is a prod.keys ("name = hex" lines, with the header key every dump has) or a
// title.keys (rights ID = title key).
func keysKind(path string, info fs.FileInfo) (FileKind, bool) {
	if info.Size() == 0 || info.Size() > maxKeysFileSize {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	prod, title, hasHeaderKey := true, true, false
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := keyLine.FindStringSubmatch(line)
		prod = prod && m != nil
		hasHeaderKey = hasHeaderKey || (m != nil && m[1] == "header_key")
		title = title && titleKeyLine.MatchString(line)
	}
	switch {
	case prod && hasHeaderKey:
		return SwitchProdKeys, true
	case title:
		return SwitchTitleKeys, true
	}
	return "", false
}
