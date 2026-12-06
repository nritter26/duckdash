package main

import (
	"strings"
	"testing"
)

func TestSubstituteQuery(t *testing.T) {
	cases := []struct {
		name   string
		expr   string
		filter Filters
		want   string
	}{
		{"all", `x{node=~"$node",namespace=~"$namespace"}[$__rate_interval]`, Filters{}, `x{node=~".*",namespace=~".*"}[5m]`},
		{"single", `kube_pod_info{node=~"$node"}`, Filters{Node: "mallardhub"}, `kube_pod_info{node=~"mallardhub"}`},
		{"regex chars", `kube_pod_info{node=~"$node"}`, Filters{Node: "a.b-c"}, `kube_pod_info{node=~"a\.b-c"}`},
		{"multi", `kube_pod_info{namespace=~"$namespace"}`, Filters{Namespace: "default,kube-system"}, `kube_pod_info{namespace=~"(default|kube-system)"}`},
		{"all value", `x{node=~"$node"}`, Filters{Node: "$__all"}, `x{node=~".*"}`},
	}
	for _, c := range cases {
		if got := substituteQuery(c.expr, c.filter); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLegendName(t *testing.T) {
	labels := map[string]string{"namespace": "default", "pod": "api-0", "node": "mallardhub"}
	cases := []struct {
		format string
		want   string
	}{
		{"{{namespace}} / {{pod}}", "default / api-0"},
		{"{{ node }}", "mallardhub"},
		{"", "mallardhub"},
		{"{{missing}}", ""},
	}
	for _, c := range cases {
		if got := legendName(c.format, labels); got != c.want {
			t.Errorf("legendName(%q) = %q, want %q", c.format, got, c.want)
		}
	}
	if got := legendName("", map[string]string{"phase": "Running"}); got != "" {
		t.Errorf("unexpected preferred name %q", got)
	}
}

func TestLoadSpec(t *testing.T) {
	spec, err := LoadSpec()
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Sections) != 7 {
		t.Fatalf("sections = %d, want 7", len(spec.Sections))
	}
	count := 0
	for _, sec := range spec.Sections {
		if sec.Title == "" || sec.ID == "" {
			t.Errorf("empty section: %+v", sec)
		}
		for _, p := range sec.Panels {
			count++
			if p.ID == "" || p.Title == "" || p.Kind == "" {
				t.Errorf("bad panel: %+v", p)
			}
			if len(p.Queries) == 0 {
				t.Errorf("%s has no queries", p.ID)
			}
			for _, q := range p.Queries {
				if q.Expr == "" {
					t.Errorf("%s has empty query", p.ID)
				}
				sub := substituteQuery(q.Expr, Filters{})
				for _, v := range []string{"$node", "$namespace", "$__rate_interval"} {
					if strings.Contains(sub, v) {
						t.Errorf("%s still has %s: %s", p.ID, v, sub)
					}
				}
			}
		}
	}
	if count != 70 {
		t.Errorf("panels = %d, want 70", count)
	}
	for _, sec := range spec.Sections {
		for _, p := range sec.Panels {
			if p.ID != "panel-12" {
				continue
			}
			if p.Span != 16 {
				t.Errorf("panel-12 span = %d, want 16", p.Span)
			}
			if p.Merge == nil {
				t.Fatal("panel-12 merge missing")
			}
			if len(p.Merge.On) != 2 || len(p.Merge.Columns) != 5 {
				t.Errorf("panel-12 merge = %+v", p.Merge)
			}
		}
	}
}

func TestMergePanelSeries(t *testing.T) {
	spec := &MergeSpec{
		On: []string{"worker", "type"},
		Columns: []MergeColumn{
			{Name: "Status", Unit: "none", Mappings: []Mapping{{Value: "1", Text: "ONLINE", Color: "#3ddcff"}}},
			{Name: "CPU", Unit: "percent"},
		},
	}
	labels := map[string]string{"worker": "mallardhub", "type": "k3s node"}
	groups := [][]Series{
		{{Name: "mallardhub", Labels: labels, Value: 1}},
		{{Name: "mallardhub", Labels: labels, Value: 55}},
	}
	got := mergePanelSeries(spec, groups)
	if len(got) != 1 {
		t.Fatalf("merged rows = %d, want 1", len(got))
	}
	if got[0].Labels["Status"] != "ONLINE" || got[0].Labels["CPU"] != "55%" {
		t.Errorf("merged labels = %v", got[0].Labels)
	}
}
