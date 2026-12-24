// Command release makes the downloads of tq: one archive for each system, with the
// program, its installer, the guide and the licences, and a file of checksums.
//
//	go run ./release -version v0.1.0 -out dist/release
//	go run ./release -version v0.1.0 -notes      the changelog's section, on stdout
//
// It is a program of its own and no part of tq: it starts the go tool, which nothing that
// ships may do. It is written in Go and not in a shell so that a release packed on
// Windows, which has no executable bit, still holds a program that starts on a Mac.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ostrenkiy/tq/internal/brand"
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
	onlyNotes := flag.Bool("notes", false, "print the version's section of CHANGELOG.md and stop")
	flag.Parse()
	if err := run(*version, *out, *onlyNotes); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(version, out string, onlyNotes bool) error {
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
	return release(".", version, out, goBuild)
}

// builder makes the program for one operating system and architecture.
type builder func(root, version, goos, goarch, out string) error

func goBuild(root, version, goos, goarch, out string) error {
	abs, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	cmd := exec.Command("go", "build", "-trimpath",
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
func release(root, version, out string, build builder) error {
	if !versionShape.MatchString(version) {
		return fmt.Errorf("%q is no version: use letters, digits, dots, plus and minus, such as v0.1.0", version)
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
	errs := make([]error, len(systems))
	slots := make(chan struct{}, 2)
	var wg sync.WaitGroup
	for i, s := range systems {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			sums[i], errs[i] = one(root, version, out, work, s, build)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "checksums.txt"), []byte(strings.Join(sums, "")), 0o644)
}

// one makes the archive of one system and returns its line of the checksums.
func one(root, version, out, work string, s system, build builder) (string, error) {
	var program []byte
	var builds [][]byte
	for _, arch := range s.goarch {
		bin := filepath.Join(work, s.goos+"-"+arch)
		if err := build(root, version, s.goos, arch, bin); err != nil {
			return "", err
		}
		data, err := os.ReadFile(bin)
		if err != nil {
			return "", err
		}
		builds = append(builds, data)
	}
	if program = builds[0]; len(builds) > 1 {
		var err error
		if program, err = universal(builds); err != nil {
			return "", err
		}
	}
	files, err := contents(root, program, s)
	if err != nil {
		return "", err
	}
	name := archiveName(version, s)
	top := folder(version, s) + "/"
	pack := packZip
	if s.goos == "linux" {
		pack = packTar
	}
	data, err := pack(top, files)
	if err != nil {
		return "", fmt.Errorf("packing %s: %w", name, err)
	}
	if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
		return "", err
	}
	fmt.Fprintf(os.Stderr, "%s  %.1f MB\n", name, float64(len(data))/1e6)
	return fmt.Sprintf("%x  %s\n", sha256.Sum256(data), name), nil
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
