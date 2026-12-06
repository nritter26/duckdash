package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func sampleDashboard(t *testing.T) *DashboardData {
	t.Helper()
	spec, err := LoadSpec()
	if err != nil {
		t.Fatal(err)
	}
	data := &DashboardData{
		Updated:          time.Date(2026, 12, 5, 12, 34, 56, 0, time.UTC),
		Filters:          Filters{},
		NodeOptions:      []string{"mallardhub", "mallard-server2", "mallard-server3"},
		NamespaceOptions: []string{"default", "kube-system"},
		RefreshSeconds:   5,
		Notifications: []Notification{
			{ID: "n1", Title: "[FIRING] TestAlert", Message: "!! test: Test from curl", Category: "mallard", Priority: 5, Timestamp: time.Date(2026, 12, 5, 12, 30, 0, 0, time.UTC), AudioURL: "/audio/n1.wav"},
			{ID: "n2", Title: "[RESOLVED] TestAlert", Message: "OK test", Category: "mallard", Priority: 2, Timestamp: time.Date(2026, 12, 5, 12, 29, 0, 0, time.UTC), AudioURL: "/audio/chime.wav"},
		},
	}
	for i, sec := range spec.Sections {
		sd := SectionData{Section: sec, Open: i == 0}
		for _, p := range sec.Panels {
			pd := PanelData{Panel: p}
			switch p.ID {
			case "panel-2":
				pd.Series = []Series{{Name: "mallardhub", Value: 1, Color: "#3DDCFF"}}
			case "panel-3":
				pd.Series = []Series{{Value: 7, Color: "#3DDCFF"}}
			case "panel-13":
				pd.Series = []Series{{Name: "mallardhub", Value: 42, Color: "#9D4DFF"}}
			case "panel-27":
				pd.Series = []Series{{
					Name: "mallardhub", Color: "#3DDCFF",
					Points: []Point{{T: 1, V: 0.1}, {T: 2, V: 0.2}, {T: 3, V: 0.15}},
				}}
			case "panel-22":
				// intentionally empty
			case "panel-12":
				pd.Series = []Series{{Name: "mallardhub", Labels: map[string]string{
					"worker": "<script>alert(1)</script>",
					"type":   "k3s node",
					"Status": "ONLINE",
					"CPU":    "12%",
					"Memory": "45%",
					"Pods":   "7",
					"GPUs":   "0",
				}, Color: "#3DDCFF"}}
			}
			sd.Panels = append(sd.Panels, pd)
		}
		data.Sections = append(data.Sections, sd)
	}
	return data
}

func TestRenderFragment(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Fragment(sampleDashboard(t))
	if err != nil {
		t.Fatal(err)
	}
	checks := []string{
		`data-sec="s1"`,
		`01 · FLEET · ALL WORKERS`,
		`id="panel-2"`,
		`Workers Offline`,
		`id="panel-13"`,
		`id="panel-27"`,
		`<svg`,
		`NO DATA`,
		`UPDATED 12:34:56`,
		`style="--span:16"`,
		`ONLINE`,
	}
	for _, c := range checks {
		if !strings.Contains(out, c) {
			t.Errorf("fragment missing %q", c)
		}
	}
	if strings.Contains(out, "<script>alert(1)</script>") {
		t.Error("pod label was not escaped")
	}
	if !strings.Contains(out, "&lt;script&gt;") {
		t.Error("expected escaped script label")
	}
}

func TestRenderPage(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Page(sampleDashboard(t))
	if err != nil {
		t.Fatal(err)
	}
	checks := []string{
		`user-scalable=yes`,
		`maximum-scale=5`,
		`/static/mallard-128.png`,
		`/static/htmx.min.js`,
		`/static/app.js`,
		`id="dash"`,
		`name="node"`,
		`name="namespace"`,
		`http-equiv="refresh"`,
		`PINCH TO ZOOM`,
		`5S REFRESH`,
		`id="alerts"`,
		`id="audio-unlock"`,
		`id="alert-audio"`,
		`/events`,
		`ENABLE AUDIO`,
		`data-refresh="5000"`,
		`[FIRING] TestAlert`,
		`[RESOLVED] TestAlert`,
	}
	for _, c := range checks {
		if !strings.Contains(out, c) {
			t.Errorf("page missing %q", c)
		}
	}
}

func TestNeonPalette(t *testing.T) {
	css, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	up := strings.ToUpper(string(css))
	for _, color := range []string{"#0D0B1A", "#3DDCFF", "#9D4DFF", "#5B3DF5", "#F018C0", "#FF6BD6", "#4D7CFF", "#C27BFF", "#FFB454", "#FF2E63"} {
		if !strings.Contains(up, color) {
			t.Errorf("app.css missing palette color %s", color)
		}
	}
}
