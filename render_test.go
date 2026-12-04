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
				pd.Series = []Series{{Name: "mallardhub", Value: 1, Color: "#2E82AA"}}
			case "panel-3":
				pd.Series = []Series{{Value: 7, Color: "#2E82AA"}}
			case "panel-13":
				pd.Series = []Series{{
					Name: "mallardhub", Color: "#E60373",
					Points: []Point{{T: 1, V: 0.1}, {T: 2, V: 0.2}, {T: 3, V: 0.15}},
				}}
			case "panel-22":
				// intentionally empty
			case "panel-24":
				pd.Series = []Series{{Name: "x", Labels: map[string]string{"namespace": "default", "pod": "<script>alert(1)</script>"}, Value: 2, Color: "#E60373"}}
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
		`01 · CLUSTER OVERVIEW`,
		`id="panel-2"`,
		`READY`,
		`id="panel-13"`,
		`<svg`,
		`ALL CLEAR`,
		`UPDATED 12:34:56`,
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
	for _, color := range []string{"#0B0320", "#140B36", "#260D45", "#2C2B7C", "#581388", "#7B1FA2", "#E61E8C", "#FF1E56", "#FF4BB4", "#1EA8FF"} {
		if !strings.Contains(up, color) {
			t.Errorf("app.css missing palette color %s", color)
		}
	}
}
