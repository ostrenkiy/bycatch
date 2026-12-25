// Command release makes the downloads of bycatch: one archive for each system, with the
// program, its installer, the guide and the licences, the Claude Code plugin with all the
// programs in it, and a file of checksums.
//
//	go run ./release -version v0.1.0 -out dist/release
//	go run ./release -version v0.1.0 -notes      the changelog's section, on stdout
//	go run ./release -version v0.1.0 -from URL   also the Homebrew formula, the Scoop entry,
//	                                             the marketplace file for Claude Code
//	                                             and the plugin for Codex (for-codex/),
//	                                             for the address where the archives will be
//
// It is a program of its own and no part of bycatch: it starts the go tool, which nothing that
// ships may do. It is written in Go and not in a shell so that a release packed on
// Windows, which has no executable bit, still holds a program that starts on a Mac.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

// system is one download. Its name is what a person sees, so it says macos and not darwin.
// A system with several architectures gets one program that holds a build for each.
type system struct {
	label  string
	goos   string
	goarch []string
}

func (s system) name() string { return s.label }

func (s system) program() string {
	if s.goos == "windows" {
		return brand.Name + ".exe"
	}
	return brand.Name
}

// systems are the builds of a release. Windows on ARM runs the Intel build.
var systems = []system{
	{"macos", "darwin", []string{"arm64", "amd64"}},
	{"linux-amd64", "linux", []string{"amd64"}},
	{"linux-arm64", "linux", []string{"arm64"}},
	{"windows-amd64", "windows", []string{"amd64"}},
}

// stamp is the time every packed file carries, so that the same source gives the same
// archives. A zip cannot hold a year before 1980.
var stamp = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// versionShape keeps a version usable as a part of a file name and of a linker flag.
var versionShape = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]*$`)

func main() {
	version := flag.String("version", "", "the version, such as v0.1.0")
	out := flag.String("out", filepath.Join("dist", "release"), "directory for the archives")
	from := flag.String("from", "", "the address the archives will have; also writes the Homebrew formula, the Scoop entry and the one-line install")
	onlyNotes := flag.Bool("notes", false, "print the version's section of CHANGELOG.md and stop")
	flag.Parse()
	if err := run(*version, *out, *from, *onlyNotes); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(version, out, from string, onlyNotes bool) error {
	if _, err := os.Stat("go.mod"); err != nil {
		return errors.New("run it at the top of the repository")
	}
	if onlyNotes {
		log, err := os.ReadFile("CHANGELOG.md")
		if err != nil {
			return err
		}
		text, err := notes(string(log), version)
		if err != nil {
			return err
		}
		fmt.Print(text)
		return nil
	}
	return release(".", version, out, from, goBuild)
}

// builder makes the program for one operating system and architecture.
type builder func(root, version, goos, goarch, out string) error

func goBuild(root, version, goos, goarch, out string) error {
	abs, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	// Without -buildvcs=false the program would name the commit, and call it changed when any
	// file of the checkout is: the version says which release it is, and nothing else.
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false",
		"-ldflags", "-s -w -X github.com/ostrenkiy/"+brand.Name+"/internal/cli.Version="+version,
		"-o", abs, "./cmd/"+brand.Name)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch)
	if text, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("building for %s/%s: %w\n%s", goos, goarch, err, text)
	}
	return nil
}

// ext is what a person there can unpack with what the system has. On a Mac that is a zip:
// Safari takes the .gz off a .tar.gz by itself and leaves a file no guide speaks of.
func (s system) ext() string {
	if s.goos == "linux" {
		return ".tar.gz"
	}
	return ".zip"
}

// folder is the one directory an archive unpacks to.
func folder(version string, s system) string {
	return brand.Name + "-" + version + "-" + s.name()
}

func archiveName(version string, s system) string {
	return folder(version, s) + s.ext()
}

// release builds and packs every system, two at a time, and writes the checksums last:
// where that file is, the archives it names are whole.
func release(root, version, out, from string, build builder) error {
	if !versionShape.MatchString(version) {
		return fmt.Errorf("%q is no version: use letters, digits, dots, plus and minus, such as v0.1.0", version)
	}
	if from != "" && !addressShape.MatchString(from) {
		return fmt.Errorf("%q is no address for downloads: it starts with https:// or file:// and has no spaces or quotes", from)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp("", brand.Name+"-release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	sums := make([]string, len(systems))
	programs := make([][]byte, len(systems))
	errs := make([]error, len(systems))
	slots := make(chan struct{}, 2)
	var wg sync.WaitGroup
	for i, s := range systems {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			programs[i], sums[i], errs[i] = one(root, version, out, work, s, build)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	pluginSum, err := packPlugin(root, version, out, programs)
	if err != nil {
		return err
	}
	if from != "" {
		sum, name, _ := strings.Cut(strings.TrimSpace(pluginSum), "  ")
		for _, f := range setup.CodexPluginFiles() {
			at := filepath.Join(out, "for-codex", filepath.FromSlash(f.Path))
			if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(at, []byte(f.Content), 0o644); err != nil {
				return err
			}
		}
		market := setup.ReleaseMarketplace(strings.TrimRight(from, "/")+"/"+name, sum)
		if err := os.WriteFile(filepath.Join(out, path.Base(setup.MarketplaceFile)), []byte(market), 0o644); err != nil {
			return err
		}
		text, err := formula(version, strings.TrimRight(from, "/"), sums)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, brand.Name+".rb"), []byte(text), 0o644); err != nil {
			return err
		}
		entry, err := scoopEntry(version, strings.TrimRight(from, "/"), sums)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, brand.Name+".json"), entry, 0o644); err != nil {
			return err
		}
		for name, text := range map[string]string{"install.sh": getSh, "install.ps1": getPs1} {
			script, err := oneLine(text, version, strings.TrimRight(from, "/"), sums)
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(out, name), []byte(script), 0o644); err != nil {
				return err
			}
		}
	}
	return os.WriteFile(filepath.Join(out, "checksums.txt"), []byte(strings.Join(sums, "")+pluginSum), 0o644)
}

// addressShape keeps an address inside the quotes of the formula, which is Ruby.
var addressShape = regexp.MustCompile(`^(https|file)://[0-9A-Za-z._~/:%+-]+$`)

//go:embed formula.rb.tmpl
var formulaText string

// homepage is where the entries point a person: the public repository with the guide. The
// one with the source is private, and who follows a link there finds nothing.
const homepage = "https://github.com/ostrenkiy/homebrew-tap"

// The one-line install: a script for each kind of shell, with the archives of this version and
// their checksums in it. They lie at the top of the public repository, at oneLineAt.
var (
	//go:embed get.sh.tmpl
	getSh string
	//go:embed get.ps1.tmpl
	getPs1 string
)

func oneLine(text, version, from string, sums []string) (string, error) {
	downloads := downloadsFrom(from, sums)
	t, err := template.New("").Option("missingkey=error").Parse(text)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	err = t.Execute(&b, map[string]any{
		"Name":     brand.Name,
		"Title":    brand.Title,
		"Version":  version,
		"At":       setup.InstallAt,
		"Homepage": homepage,
		"Mac":      downloads["macos"],
		"Intel":    downloads["linux-amd64"],
		"Arm":      downloads["linux-arm64"],
		"Windows":  downloads["windows-amd64"],
	})
	return b.String(), err
}

type download struct{ URL, Sum string }

// downloadsFrom is each system's archive with its address and checksum. sums are the lines
// of the checksums, in the order of systems.
func downloadsFrom(from string, sums []string) map[string]download {
	downloads := map[string]download{}
	for i, s := range systems {
		sum, name, _ := strings.Cut(strings.TrimSpace(sums[i]), "  ")
		downloads[s.name()] = download{from + "/" + name, sum}
	}
	return downloads
}

// scoopEntry is the manifest for Scoop, the package manager for command-line programs on
// Windows. "suggest" is a line it prints, and no dependency: Git may be there without Scoop.
func scoopEntry(version, from string, sums []string) ([]byte, error) {
	for _, s := range systems {
		if s.goos != "windows" {
			continue
		}
		d := downloadsFrom(from, sums)[s.name()]
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "    ")
		err := enc.Encode(struct {
			Version      string            `json:"version"`
			Description  string            `json:"description"`
			Homepage     string            `json:"homepage"`
			License      string            `json:"license"`
			Suggest      map[string]string `json:"suggest"`
			Architecture any               `json:"architecture"`
			Bin          string            `json:"bin"`
			Notes        []string          `json:"notes"`
		}{
			Version:     strings.TrimPrefix(version, "v"),
			Description: "Inbox for what coding agents leave behind",
			Homepage:    homepage,
			License:     "Apache-2.0",
			Suggest:     map[string]string{"Git for Windows, whose Git Bash the hooks need": "main/git"},
			Architecture: map[string]any{"64bit": map[string]string{
				"url": d.URL, "hash": d.Sum, "extract_dir": folder(version, s),
			}},
			Bin:   s.program(),
			Notes: []string{"Next, once for this computer: " + brand.Cmd("setup"), "Restart Claude Code or Codex if one is running."},
		})
		return b.Bytes(), err
	}
	return nil, errors.New("there is no download for Windows")
}

// formula is the Homebrew formula for the archives. It is a formula and not a cask: Homebrew marks what
// a cask downloads for macOS to check, and macOS does not start a program that is marked
// and not signed with Apple.
func formula(version, from string, sums []string) (string, error) {
	downloads := downloadsFrom(from, sums)
	t, err := template.New("").Option("missingkey=error").Parse(formulaText)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	err = t.Execute(&b, map[string]any{
		"Name":     brand.Name,
		"Homepage": homepage,
		"Class":    strings.ToUpper(brand.Name[:1]) + brand.Name[1:],
		"Version":  strings.TrimPrefix(version, "v"),
		"Mac":      downloads["macos"],
		"Intel":    downloads["linux-amd64"],
		"Arm":      downloads["linux-arm64"],
	})
	return b.String(), err
}

// pluginArchive is the download that Claude Code installs by itself.
func pluginArchive(version string) string {
	return brand.Name + "-" + version + "-claude-code-plugin.zip"
}

// packPlugin makes the Claude Code plugin with the programs of all systems in it, and returns
// its line of the checksums. programs are in the order of systems.
func packPlugin(root, version, out string, programs [][]byte) (string, error) {
	var files []file
	for _, f := range setup.ReleasePlugin(version) {
		mode := os.FileMode(0o644)
		if f.Path == setup.PluginStart {
			mode = 0o755
		}
		files = append(files, file{f.Path, mode, []byte(f.Content)})
	}
	for _, name := range []string{"LICENSE", "THIRD_PARTY.md"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return "", err
		}
		files = append(files, file{name, 0o644, data})
	}
	for i, s := range systems {
		name := setup.PluginLib + s.name()
		if s.goos == "windows" {
			name = setup.PluginStart + ".exe"
		}
		files = append(files, file{name, 0o755, programs[i]})
	}
	name := pluginArchive(version)
	data, err := packZip(brand.Name+"/", files)
	if err != nil {
		return "", fmt.Errorf("packing %s: %w", name, err)
	}
	return write(out, name, data)
}

// write puts an archive into out and returns its line of the checksums.
func write(out, name string, data []byte) (string, error) {
	if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
		return "", err
	}
	fmt.Fprintf(os.Stderr, "%s  %.1f MB\n", name, float64(len(data))/1e6)
	return fmt.Sprintf("%x  %s\n", sha256.Sum256(data), name), nil
}

// one makes the archive of one system and returns the program and the archive's line of the
// checksums.
func one(root, version, out, work string, s system, build builder) ([]byte, string, error) {
	var program []byte
	var builds [][]byte
	for _, arch := range s.goarch {
		bin := filepath.Join(work, s.goos+"-"+arch)
		if err := build(root, version, s.goos, arch, bin); err != nil {
			return nil, "", err
		}
		data, err := os.ReadFile(bin)
		if err != nil {
			return nil, "", err
		}
		builds = append(builds, data)
	}
	if program = builds[0]; len(builds) > 1 {
		var err error
		if program, err = universal(builds); err != nil {
			return nil, "", err
		}
	}
	files, err := contents(root, program, s)
	if err != nil {
		return nil, "", err
	}
	name := archiveName(version, s)
	top := folder(version, s) + "/"
	pack := packZip
	if s.goos == "linux" {
		pack = packTar
	}
	data, err := pack(top, files)
	if err != nil {
		return nil, "", fmt.Errorf("packing %s: %w", name, err)
	}
	sum, err := write(out, name, data)
	return program, sum, err
}

type file struct {
	name string
	mode os.FileMode
	data []byte
}

func contents(root string, program []byte, s system) ([]file, error) {
	installer := "install.sh"
	if s.goos == "windows" {
		installer = "install.ps1"
	}
	files := []file{
		{name: s.program(), mode: 0o755, data: program},
		{name: "system.txt", mode: 0o644, data: []byte(s.name() + "\n")},
	}
	for _, f := range []struct {
		from, name string
		mode       os.FileMode
	}{
		{filepath.Join(root, "release", installer), installer, 0o755},
		{filepath.Join(root, "docs", "getting-started.md"), "GETTING-STARTED.md", 0o644},
		{filepath.Join(root, "LICENSE"), "LICENSE", 0o644},
		{filepath.Join(root, "THIRD_PARTY.md"), "THIRD_PARTY.md", 0o644},
	} {
		data, err := os.ReadFile(f.from)
		if err != nil {
			return nil, err
		}
		files = append(files, file{f.name, f.mode, data})
	}
	if s.goos == "linux" {
		// With it a server updates itself (docs/shared-inbox.md).
		data, err := os.ReadFile(filepath.Join(root, "deploy", "server-update.sh"))
		if err != nil {
			return nil, err
		}
		files = append(files, file{"server-update.sh", 0o755, data})
	}
	return files, nil
}

// universal joins Mac programs for several processors into one, as Apple's lipo does: a
// header that says for which processor each part is and where it starts, then the parts as
// they are. Each keeps the signature the Go linker gave it.
func universal(builds [][]byte) ([]byte, error) {
	const align = 14 // parts start at multiples of 16 KiB, the page size of Apple silicon
	be := binary.BigEndian
	head := be.AppendUint32(nil, 0xcafebabe)
	head = be.AppendUint32(head, uint32(len(builds)))
	var body []byte
	at := 1 << align
	for _, b := range builds {
		if len(b) < 12 || binary.LittleEndian.Uint32(b) != 0xfeedfacf {
			return nil, errors.New("a build for macOS is no 64-bit Mach-O program")
		}
		head = append(head, be.AppendUint32(nil, binary.LittleEndian.Uint32(b[4:]))...)
		head = append(head, be.AppendUint32(nil, binary.LittleEndian.Uint32(b[8:]))...)
		head = be.AppendUint32(head, uint32(at))
		head = be.AppendUint32(head, uint32(len(b)))
		head = be.AppendUint32(head, align)
		size := (len(b) + 1<<align - 1) >> align << align
		body = append(body, b...)
		body = append(body, make([]byte, size-len(b))...)
		at += size
	}
	return append(append(head, make([]byte, 1<<align-len(head))...), body...), nil
}

func packTar(top string, files []file) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		h := &tar.Header{Typeflag: tar.TypeReg, Name: top + f.name, Mode: int64(f.mode), Size: int64(len(f.data)), ModTime: stamp}
		if err := tw.WriteHeader(h); err != nil {
			return nil, err
		}
		if _, err := tw.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func packZip(top string, files []file) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		h := &zip.FileHeader{Name: top + f.name, Method: zip.Deflate, Modified: stamp}
		h.SetMode(f.mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// notes is the section of the changelog under "## VERSION", without its heading. A
// version that has none is refused: a release that says nothing about itself was made
// too early.
func notes(log, version string) (string, error) {
	var body []string
	found := false
	for _, line := range strings.Split(log, "\n") {
		if head, ok := strings.CutPrefix(line, "## "); ok {
			if found {
				break
			}
			fields := strings.Fields(head)
			found = version != "" && len(fields) > 0 && fields[0] == version
			continue
		}
		if found {
			body = append(body, line)
		}
	}
	text := strings.TrimSpace(strings.Join(body, "\n"))
	if text == "" {
		return "", fmt.Errorf("CHANGELOG.md says nothing under \"## %s\"", version)
	}
	return text + "\n", nil
}
