package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/macho"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The programs are stand-ins: building five of them is the workflow's job, and these
// tests are about what a person who unpacks an archive finds.
func fakeBuild(_, version, goos, goarch, out string) error {
	return os.WriteFile(out, fakeProgram(version, goos, goarch), 0o600)
}

func fakeProgram(version, goos, goarch string) []byte {
	text := []byte(version + " for " + goos + "/" + goarch)
	if goos != "darwin" {
		return text
	}
	cpu := uint32(macho.CpuArm64)
	if goarch == "amd64" {
		cpu = uint32(macho.CpuAmd64)
	}
	head := make([]byte, 32) // a Mach-O header without any load command
	for i, v := range []uint32{macho.Magic64, cpu, 0, uint32(macho.TypeExec)} {
		binary.LittleEndian.PutUint32(head[4*i:], v)
	}
	return append(head, text...)
}

type packed struct {
	mode os.FileMode
	data string
}

func unpack(t *testing.T, path string) map[string]packed {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]packed{}
	if strings.HasSuffix(path, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range zr.File {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(r)
			if err != nil {
				t.Fatal(err)
			}
			files[f.Name] = packed{f.Mode(), string(data)}
		}
		return files
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		files[h.Name] = packed{h.FileInfo().Mode(), string(data)}
	}
}

func TestEachArchiveHoldsWhatAPersonNeeds(t *testing.T) {
	out := t.TempDir()
	if err := release("..", "v9.8.7", out, "", fakeBuild); err != nil {
		t.Fatal(err)
	}
	sums, err := os.ReadFile(filepath.Join(out, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(sums), "\n"); n != len(systems)+1 {
		t.Errorf("checksums.txt has %d lines for %d archives and the plugin", n, len(systems))
	}
	for _, s := range systems {
		name := archiveName("v9.8.7", s)
		if !strings.Contains(string(sums), "  "+name+"\n") {
			t.Errorf("checksums.txt does not name %s", name)
		}
		files := unpack(t, filepath.Join(out, name))
		top := "bycatch-v9.8.7-" + s.name() + "/"
		program, installer, other := "bycatch", "install.sh", "install.ps1"
		if s.goos == "windows" {
			program, installer, other = "bycatch.exe", "install.ps1", "install.sh"
		}
		for _, want := range []string{program, installer, "system.txt", "GETTING-STARTED.md", "LICENSE", "THIRD_PARTY.md"} {
			f, ok := files[top+want]
			if !ok || f.data == "" {
				t.Errorf("%s: %s is missing or empty", name, want)
			}
			if strings.Contains(f.data, "\r") {
				t.Errorf("%s: %s has CRLF line ends, which sh cannot read", name, want)
			}
		}
		if _, ok := files[top+other]; ok {
			t.Errorf("%s holds %s, which is for another system", name, other)
		}
		want := 6
		if s.goos == "linux" {
			want++
			if f := files[top+"server-update.sh"]; f.mode&0o111 == 0 || !strings.HasPrefix(f.data, "#!/bin/sh\n") {
				t.Errorf("%s: server-update.sh is missing or would not start", name)
			}
		}
		if len(files) != want {
			t.Errorf("%s holds %d files, want %d", name, len(files), want)
		}
		got := files[top+program]
		if got.mode&0o111 == 0 {
			t.Errorf("%s: the program has mode %v and would not start", name, got.mode)
		}
		if s.goos != "darwin" {
			if want := string(fakeProgram("v9.8.7", s.goos, s.goarch[0])); got.data != want {
				t.Errorf("%s: the program is %q, want %q", name, got.data, want)
			}
		} else {
			testUniversal(t, []byte(got.data), "v9.8.7", s)
		}
		if got := files[top+"system.txt"].data; got != s.name()+"\n" {
			t.Errorf("%s: system.txt says %q", name, got)
		}
	}
}

// The standard library reads such files, so it says whether this one is well made.
func testUniversal(t *testing.T, data []byte, version string, s system) {
	t.Helper()
	fat, err := macho.NewFatFile(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("the program for macOS: %v", err)
	}
	if len(fat.Arches) != len(s.goarch) {
		t.Fatalf("the program for macOS holds %d builds, want %d", len(fat.Arches), len(s.goarch))
	}
	for i, a := range fat.Arches {
		if a.Offset%(1<<14) != 0 || a.Align != 14 {
			t.Errorf("part %d starts at %d, aligned to 2^%d", i, a.Offset, a.Align)
		}
		if got, want := data[a.Offset:a.Offset+a.Size], fakeProgram(version, s.goos, s.goarch[i]); !bytes.Equal(got, want) {
			t.Errorf("part %d is %q, want %q", i, got, want)
		}
	}
}

// The plugin starts on every system without anything else installed: it holds each program,
// marked as one, where the script that starts it looks.
func TestThePluginBringsEveryProgram(t *testing.T) {
	out := t.TempDir()
	if err := release("..", "v9.8.7", out, "https://example.com/dl/", fakeBuild); err != nil {
		t.Fatal(err)
	}
	name := pluginArchive("v9.8.7")
	files := unpack(t, filepath.Join(out, name))
	for _, want := range []string{"bin/bycatch", "bin/bycatch.exe", "lib/bycatch-macos", "lib/bycatch-linux-amd64", "lib/bycatch-linux-arm64"} {
		f, ok := files["bycatch/"+want]
		if !ok || f.mode&0o111 == 0 {
			t.Errorf("%s is missing or would not start (mode %v)", want, f.mode)
		}
		// The script picks a program by its name, so a name in one place only starts nothing.
		if base, ok := strings.CutPrefix(want, "lib/"); ok && !strings.Contains(files["bycatch/bin/bycatch"].data, "/../lib/"+base+" ") {
			t.Errorf("the script never starts %s", want)
		}
	}
	for file, goos := range map[string]string{"bin/bycatch.exe": "windows/amd64", "lib/bycatch-linux-amd64": "linux/amd64", "lib/bycatch-linux-arm64": "linux/arm64"} {
		if got := files["bycatch/"+file].data; got != "v9.8.7 for "+goos {
			t.Errorf("%s is %q", file, got)
		}
	}
	for _, want := range []string{".claude-plugin/plugin.json", "hooks/hooks.json", "skills/bycatch/SKILL.md", "skills/setup/SKILL.md", "README.md", "LICENSE", "THIRD_PARTY.md"} {
		if files["bycatch/"+want].data == "" {
			t.Errorf("%s is missing or empty", want)
		}
	}

	raw, err := os.ReadFile(filepath.Join(out, name))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "marketplace.json"))
	if err != nil {
		t.Fatal(err)
	}
	var market struct {
		Plugins []struct {
			Name   string
			Source struct{ Source, URL, SHA256 string }
		}
	}
	if err := json.Unmarshal(data, &market); err != nil {
		t.Fatal(err)
	}
	if len(market.Plugins) != 1 {
		t.Fatalf("the marketplace lists %d plugins:\n%s", len(market.Plugins), data)
	}
	got := market.Plugins[0]
	if got.Name != "bycatch" || got.Source.Source != "archive" || got.Source.URL != "https://example.com/dl/"+name || got.Source.SHA256 != fmt.Sprintf("%x", sha256.Sum256(raw)) {
		t.Errorf("the marketplace does not name the archive:\n%s", data)
	}

	// What Codex finds in the repository of the downloads, next to all this.
	for _, want := range []string{".agents/plugins/marketplace.json", "codex/bycatch/.codex-plugin/plugin.json", "codex/bycatch/hooks/hooks.json", "codex/bycatch/skills/setup/SKILL.md"} {
		if data, _ := os.ReadFile(filepath.Join(out, "for-codex", filepath.FromSlash(want))); len(data) == 0 {
			t.Errorf("for-codex/%s is missing or empty", want)
		}
	}
}

func TestAUniversalProgramTakesOnlyMacBuilds(t *testing.T) {
	if _, err := universal([][]byte{[]byte("not a program at all")}); err == nil {
		t.Error("something that is no Mac program was taken")
	}
}

func TestTheSameSourceGivesTheSameArchives(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, out := range []string{a, b} {
		if err := release("..", "v1.0.0", out, "", fakeBuild); err != nil {
			t.Fatal(err)
		}
	}
	x, _ := os.ReadFile(filepath.Join(a, "checksums.txt"))
	y, _ := os.ReadFile(filepath.Join(b, "checksums.txt"))
	if len(x) == 0 || !bytes.Equal(x, y) {
		t.Errorf("two runs differ:\n%s\n%s", x, y)
	}
}

func TestAVersionThatIsNoFileNameIsRefused(t *testing.T) {
	for _, v := range []string{"", "../v1", "v1 0", "v1/2", "-v1"} {
		if err := release("..", v, t.TempDir(), "", fakeBuild); err == nil {
			t.Errorf("version %q was taken", v)
		}
	}
}

// The formula has to name each archive with its own checksum: Homebrew refuses a download
// that does not fit, and a person can do nothing about it.
func TestTheFormulaNamesTheArchivesAndTheirChecksums(t *testing.T) {
	out := t.TempDir()
	if err := release("..", "v9.8.7", out, "https://example.com/dl/v9.8.7/", fakeBuild); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "bycatch.rb"))
	if err != nil {
		t.Fatal(err)
	}
	formula := string(data)
	sums, err := os.ReadFile(filepath.Join(out, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(sums)), "\n") {
		sum, name, _ := strings.Cut(line, "  ")
		pair := "url \"https://example.com/dl/v9.8.7/" + name + "\"\n"
		at := strings.Index(formula, pair)
		if strings.Contains(name, "windows") || name == pluginArchive("v9.8.7") {
			if at >= 0 {
				t.Errorf("the formula names %s, which is not for Homebrew", name)
			}
			continue
		}
		if at < 0 || !strings.HasPrefix(strings.TrimSpace(formula[at+len(pair):]), "sha256 \""+sum+"\"") {
			t.Errorf("the formula lacks %s with its checksum:\n%s", name, formula)
		}
	}
	for _, want := range []string{"class Bycatch < Formula\n", "version \"9.8.7\"\n", "homepage \"https://github.com/ostrenkiy/homebrew-tap\"\n", "bin.install \"bycatch\"\n"} {
		if !strings.Contains(formula, want) {
			t.Errorf("the formula lacks %q:\n%s", want, formula)
		}
	}
}

// Scoop looks for the program in the folder that the zip unpacks to.
func TestTheScoopEntryFitsTheArchiveForWindows(t *testing.T) {
	out := t.TempDir()
	if err := release("..", "v9.8.7", out, "https://example.com/dl", fakeBuild); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "bycatch.json"))
	if err != nil {
		t.Fatal(err)
	}
	var entry struct {
		Version, Bin string
		Architecture map[string]struct {
			URL, Hash string
			Dir       string `json:"extract_dir"`
		}
	}
	if err := json.Unmarshal(data, &entry); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	got := entry.Architecture["64bit"]
	archive := filepath.Join(out, "bycatch-v9.8.7-windows-amd64.zip")
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Version != "9.8.7" || got.URL != "https://example.com/dl/bycatch-v9.8.7-windows-amd64.zip" || got.Hash != fmt.Sprintf("%x", sha256.Sum256(raw)) {
		t.Errorf("the entry does not name the archive: %s", data)
	}
	if _, ok := unpack(t, archive)[got.Dir+"/"+entry.Bin]; !ok {
		t.Errorf("the zip has no %s/%s", got.Dir, entry.Bin)
	}
}

// The one-line install names the archive of each system with its checksum, and nothing in it is
// left open.
func TestTheOneLineInstallNamesTheArchivesAndTheirChecksums(t *testing.T) {
	out := t.TempDir()
	if err := release("..", "v9.8.7", out, "https://example.com/dl", fakeBuild); err != nil {
		t.Fatal(err)
	}
	sums, err := os.ReadFile(filepath.Join(out, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	scripts := map[string]string{}
	for _, name := range []string{"install.sh", "install.ps1"} {
		data, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range data {
			if c > 126 {
				t.Fatalf("%s has a character that is not ASCII at %d", name, i)
			}
		}
		scripts[name] = string(data)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(sums)), "\n") {
		sum, name, _ := strings.Cut(line, "  ")
		if name == pluginArchive("v9.8.7") {
			continue
		}
		script, want := "install.sh", "url=https://example.com/dl/"+name+" sum="+sum+" ;;"
		if strings.Contains(name, "windows") {
			script, want = "install.ps1", "$url = 'https://example.com/dl/"+name+"'\n    $sum = '"+sum+"'\n"
		}
		if !strings.Contains(scripts[script], want) {
			t.Errorf("%s lacks %q", script, want)
		}
	}
}

func TestAnAddressThatCouldLeaveItsQuotesIsRefused(t *testing.T) {
	for _, from := range []string{"example.com/dl", "https://example.com/\"; system(\"x\")", "https://example.com/#{1}", "https://example.com/a b"} {
		if err := release("..", "v1.0.0", t.TempDir(), from, fakeBuild); err == nil {
			t.Errorf("address %q was taken", from)
		}
	}
}

func TestNotesAreTheVersionsOwnSection(t *testing.T) {
	const log = "# Changelog\n\n## Unreleased\n\n- not yet\n\n## v0.2.0 (2027-01-10)\n\n- second\n\n### Fixed\n\n- a thing\n\n## v0.1.0 (2027-01-02)\n\n- first\n"
	got, err := notes(log, "v0.2.0")
	if err != nil || got != "- second\n\n### Fixed\n\n- a thing\n" {
		t.Errorf("notes of v0.2.0: %q, %v", got, err)
	}
	if got, err := notes(log, "v0.1.0"); err != nil || got != "- first\n" {
		t.Errorf("notes of v0.1.0: %q, %v", got, err)
	}
	for _, v := range []string{"v0.3.0", "v0.2", "v0.1.00"} {
		if _, err := notes(log, v); err == nil {
			t.Errorf("%s has no section, and was taken", v)
		}
	}
}

// The guide is read in three places: here, in every download, and at the top of the repository with the
// entries for Homebrew. A link to a file beside it leads nowhere in the last two.
func TestTheGuideLinksWorkEverywhere(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "docs", "getting-started.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range regexp.MustCompile(`\]\(([^)]*)\)`).FindAllStringSubmatch(string(text), -1) {
		if !strings.HasPrefix(link[1], "https://") && !strings.HasPrefix(link[1], "#") {
			t.Errorf("the link to %s is neither a full address nor inside the guide", link[1])
		}
	}
}
