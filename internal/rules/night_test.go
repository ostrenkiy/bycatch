package rules

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestTheNightShiftIsOffUntilSomebodySaysSo(t *testing.T) {
	for _, text := range []string{Preset(), "[kinds.task]\nhome = \"buffer\"\n", "[night]\nminutes = 30\n[kinds.task]\nhome = \"buffer\"\n"} {
		if r, err := Parse(text, "x"); err != nil || r.NightItems != 0 {
			t.Errorf("%.40q: %d items, %v", text, r.NightItems, err)
		}
	}
	for _, bad := range []string{"items = 4", "items = -1", "items = 1\nminutes = 5", "minutes = 600", "every = \"1d\""} {
		if _, err := Parse("[night]\n"+bad+"\n[kinds.task]\nhome = \"buffer\"\n", "x"); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

func TestSetNight(t *testing.T) {
	const kinds = "[kinds.task]\nhome = \"buffer\"\n"
	for name, text := range map[string]string{
		"the preset": Preset(), "no table": kinds, "a table": "[night] # mine\nitems = 1\n\n" + kinds,
		"line ends of Windows": strings.ReplaceAll("[night]\nminutes = 20\n"+kinds, "\n", "\r\n"),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(Path(dir), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			if r, err := SetNight(dir, 2, 90); err != nil || r.NightItems != 2 || r.NightTime != 90*time.Minute {
				t.Fatalf("on: %+v, %v", r, err)
			}
			if r, err := SetNight(dir, 0, 0); err != nil || r.NightItems != 0 || r.NightTime != 90*time.Minute {
				t.Fatalf("off: %+v, %v", r, err)
			}
			b, _ := os.ReadFile(Path(dir))
			if strings.Count(string(b), "[night]") != 1 || strings.Count(string(b), "\n")-strings.Count(text, "\n") > 5 {
				t.Errorf("%s", b)
			}
			if strings.Contains(text, "\r\n") && strings.Count(string(b), "\n") != strings.Count(string(b), "\r\n") {
				t.Errorf("the line ends are mixed: %q", b)
			}
			if _, err := SetNight(dir, 9, 60); err == nil {
				t.Error("nine items were taken")
			}
		})
	}
}
