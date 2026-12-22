package flarepkg

import (
	"archive/zip"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"

	"openloc/internal/file"
	"openloc/internal/httputil"
	"openloc/internal/parser"
)

// Limits of one package.
const (
	// MaxPackageSize is the largest zip an upload takes.
	MaxPackageSize = 500 << 20
	// maxEntries and maxUncompressed bound a zip whose directory promises
	// far more than its size (a zip bomb).
	maxEntries      = 50_000
	maxUncompressed = 2 << 30
	// maxFiles is the most files one package adds to a project.
	maxFiles = 5_000
)

// scanned is what a package's zip holds.
type scanned struct {
	// projectFile is the .flprj's entry name, as stored.
	projectFile string
	// language is the .flprj's xml:lang; "" when it names none.
	language string
	files    []scannedFile
}

// scannedFile is a file to translate.
type scannedFile struct {
	// entry is the entry name, as stored; name is the path relative to the
	// .flprj's folder, with forward slashes, which the file is called in the
	// project.
	entry, name    string
	size           int64
	trackedChanges bool
}

func clientError(format string, args ...any) error {
	return httputil.NewClientError(fmt.Sprintf(format, args...))
}

// entryPath is an entry name with forward slashes. ok is false for a name
// that leaves the archive: absolute, with a drive letter, or with "..".
func entryPath(name string) (string, bool) {
	p := strings.ReplaceAll(name, `\`, "/")
	if p == "" || strings.HasPrefix(p, "/") || (len(p) > 1 && p[1] == ':') {
		return "", false
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return "", false
		}
	}
	return p, true
}

// scan reads the zip's directory, the project file and every file that may be
// one to translate. Anything the uploader can fix is a httputil.ClientError.
func scan(zr *zip.Reader) (scanned, error) {
	if len(zr.File) > maxEntries {
		return scanned{}, clientError("The zip holds more than %d files.", maxEntries)
	}
	var total uint64
	var projects []*zip.File
	for _, f := range zr.File {
		total += f.UncompressedSize64
		p, ok := entryPath(f.Name)
		if !ok {
			return scanned{}, clientError("The zip holds a file outside its folders: %s.", f.Name)
		}
		if strings.HasSuffix(strings.ToLower(p), ".flprj") && !f.FileInfo().IsDir() {
			projects = append(projects, f)
		}
	}
	if total > maxUncompressed {
		return scanned{}, clientError("The zip holds more than %d GB once unpacked.", maxUncompressed>>30)
	}
	switch len(projects) {
	case 0:
		return scanned{}, clientError("The zip holds no MadCap Flare project file (.flprj). Zip the whole project folder, or export it from Flare (Project > Export Project).")
	case 1:
	default:
		return scanned{}, clientError("The zip holds more than one MadCap Flare project file (.flprj). Zip one project.")
	}
	out := scanned{projectFile: projects[0].Name}
	content, err := readEntry(projects[0])
	if err != nil {
		return scanned{}, err
	}
	lang, ok := parser.FlareProjectLanguage(content)
	if !ok {
		return scanned{}, clientError("%s is not a MadCap Flare project file.", projects[0].Name)
	}
	out.language = lang

	projectPath, _ := entryPath(projects[0].Name)
	root := path.Dir(projectPath) + "/"
	if root == "./" {
		root = ""
	}
	for _, f := range zr.File {
		p, _ := entryPath(f.Name)
		name, ok := strings.CutPrefix(p, root)
		if !ok || f.FileInfo().IsDir() || !(strings.HasPrefix(name, "Content/") || strings.HasPrefix(name, "Project/")) {
			continue
		}
		if parser.FormatFromFilename(name) != "flare" && !isTopicName(name) {
			continue
		}
		if f.UncompressedSize64 > file.MaxUploadSize {
			return scanned{}, clientError("%s is larger than %d MB, the limit for one file.", name, file.MaxUploadSize>>20)
		}
		content, err := readEntry(f)
		if err != nil {
			return scanned{}, err
		}
		if parser.DetectFormat(name, content) != "flare" {
			continue
		}
		out.files = append(out.files, scannedFile{
			entry: f.Name, name: name, size: int64(len(content)),
			trackedChanges: parser.FlareHasTrackedChanges(content),
		})
	}
	if len(out.files) == 0 {
		return scanned{}, clientError("The project has no files to translate: no topics, snippets, tables of contents or other MadCap Flare files under Content or Project.")
	}
	if len(out.files) > maxFiles {
		return scanned{}, clientError("The project has %d files to translate; one upload takes at most %d.", len(out.files), maxFiles)
	}
	sort.Slice(out.files, func(i, j int) bool { return out.files[i].name < out.files[j].name })
	return out, nil
}

// isTopicName reports a name that may be a topic: an .htm or .html file, which
// is a topic when its content says so.
func isTopicName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".htm") || strings.HasSuffix(lower, ".html")
}

// readEntry reads one entry whole, up to the file upload limit.
func readEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, clientError("%s could not be read from the zip. Zip the project again.", f.Name)
	}
	defer rc.Close()
	content, err := io.ReadAll(io.LimitReader(rc, file.MaxUploadSize+1))
	if err != nil {
		return nil, clientError("%s could not be read from the zip. Zip the project again.", f.Name)
	}
	if len(content) > file.MaxUploadSize {
		return nil, clientError("%s is larger than %d MB, the limit for one file.", f.Name, file.MaxUploadSize>>20)
	}
	return content, nil
}
