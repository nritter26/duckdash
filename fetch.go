package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var palette = []string{
	"#3DDCFF",
	"#9D4DFF",
	"#F018C0",
	"#4D7CFF",
	"#FF6BD6",
	"#C27BFF",
	"#FFB454",
	"#FF2E63",
}

type Filters struct {
	Node      string
	Namespace string
}

func (f Filters) key() string {
	return f.Node + "\x00" + f.Namespace
}

type Series struct {
	Name   string
	Labels map[string]string
	Value  float64
	Points []Point
	Color  string
}

type PanelData struct {
	Panel  Panel
	Series []Series
	Err    string
}

type SectionData struct {
	Section Section
	Panels  []PanelData
	Open    bool
}

type DashboardData struct {
	Sections         []SectionData
	Updated          time.Time
	Filters          Filters
	NodeOptions      []string
	NamespaceOptions []string
	Notifications    []Notification
	RefreshSeconds   int
	WindowLabel      string
	Err              string
}

func (d DashboardData) RefreshMS() int {
	if d.RefreshSeconds <= 0 {
		return 5000
	}
	return d.RefreshSeconds * 1000
}

func (d DashboardData) RefreshSecs() int {
	if d.RefreshSeconds <= 0 {
		return 5
	}
	return d.RefreshSeconds
}

type cacheEntry struct {
	data *DashboardData
	at   time.Time
}

type optionsCache struct {
	nodes      []string
	namespaces []string
	at         time.Time
}

type Service struct {
	Spec     *DashboardSpec
	Prom     *PromClient
	Interval time.Duration
	Window   time.Duration
	Step     time.Duration
	Now      func() time.Time

	mu      sync.Mutex
	cache   map[string]cacheEntry
	buildMu sync.Mutex
	optsMu  sync.Mutex
	opts    optionsCache
}

func NewService(spec *DashboardSpec, prom *PromClient, interval, window, step time.Duration) *Service {
	return &Service{
		Spec:     spec,
		Prom:     prom,
		Interval: interval,
		Window:   window,
		Step:     step,
		Now:      time.Now,
		cache:    make(map[string]cacheEntry),
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) Dashboard(ctx context.Context, f Filters, force bool) (*DashboardData, error) {
	now := s.now()
	key := f.key()

	s.mu.Lock()
	if e, ok := s.cache[key]; ok && !force && now.Sub(e.at) < s.Interval {
		s.mu.Unlock()
		return e.data, nil
	}
	s.mu.Unlock()

	s.buildMu.Lock()
	defer s.buildMu.Unlock()

	s.mu.Lock()
	if e, ok := s.cache[key]; ok && !force && now.Sub(e.at) < s.Interval {
		s.mu.Unlock()
		return e.data, nil
	}
	s.mu.Unlock()

	data := s.build(ctx, f, now)
	s.mu.Lock()
	s.cache[key] = cacheEntry{data: data, at: now}
	s.mu.Unlock()
	return data, nil
}

func windowLabel(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	if d < time.Hour {
		return strings.ToUpper(strconv.Itoa(int(d.Minutes()))) + "M"
	}
	hours := d / time.Hour
	rest := d % time.Hour
	label := strings.ToUpper(strconv.Itoa(int(hours))) + "H"
	if rest > 0 {
		label += strings.ToUpper(strconv.Itoa(int(rest.Minutes()))) + "M"
	}
	return label
}

func (s *Service) build(ctx context.Context, f Filters, now time.Time) *DashboardData {
	data := &DashboardData{Updated: now, Filters: f, WindowLabel: windowLabel(s.Window)}
	data.NodeOptions, data.NamespaceOptions = s.options(ctx)

	sections := make([]SectionData, len(s.Spec.Sections))
	for i, sec := range s.Spec.Sections {
		sections[i] = SectionData{
			Section: sec,
			Panels:  make([]PanelData, len(sec.Panels)),
			Open:    i == 0,
		}
	}

	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for si := range s.Spec.Sections {
		for pi := range s.Spec.Sections[si].Panels {
			wg.Add(1)
			go func(si, pi int) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				panel := s.Spec.Sections[si].Panels[pi]
				sections[si].Panels[pi] = s.fetchPanel(ctx, panel, f, now)
			}(si, pi)
		}
	}
	wg.Wait()
	data.Sections = sections

	failed := 0
	for _, sec := range sections {
		for _, pd := range sec.Panels {
			if pd.Err != "" {
				failed++
			}
		}
	}
	if failed > 0 {
		data.Err = fmt.Sprintf("%d QUERIES FAILED", failed)
	}
	return data
}

func (s *Service) fetchPanel(ctx context.Context, p Panel, f Filters, now time.Time) PanelData {
	pd := PanelData{Panel: p}
	groups := make([][]Series, len(p.Queries))
	colorIndex := 0
	for qi, q := range p.Queries {
		expr := substituteQuery(q.Expr, f)
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if p.Kind == "timeseries" {
			rows, err := s.Prom.QueryRange(qctx, expr, now.Add(-s.Window), now, s.Step)
			cancel()
			if err != nil {
				pd.Err = err.Error()
				continue
			}
			for _, row := range rows {
				name := displayName(p, legendName(q.Legend, row.Labels), row.Labels)
				value := lastPointValue(row.Points)
				color := seriesColor(p, name, row.Labels, colorIndex, value)
				colorIndex++
				groups[qi] = append(groups[qi], Series{
					Name:   name,
					Labels: row.Labels,
					Value:  value,
					Points: row.Points,
					Color:  color,
				})
			}
		} else {
			samples, err := s.Prom.Query(qctx, expr)
			cancel()
			if err != nil {
				pd.Err = err.Error()
				continue
			}
			for _, sample := range samples {
				name := displayName(p, legendName(q.Legend, sample.Labels), sample.Labels)
				color := seriesColor(p, name, sample.Labels, colorIndex, sample.Value)
				colorIndex++
				groups[qi] = append(groups[qi], Series{
					Name:   name,
					Labels: sample.Labels,
					Value:  sample.Value,
					Color:  color,
				})
			}
		}
	}
	if p.Merge != nil {
		pd.Series = mergePanelSeries(p.Merge, groups)
	} else {
		for _, group := range groups {
			pd.Series = append(pd.Series, group...)
		}
	}
	sortSeries(pd)
	return pd
}

func mergePanelSeries(spec *MergeSpec, groups [][]Series) []Series {
	if spec == nil || len(spec.On) == 0 || len(spec.Columns) == 0 {
		return nil
	}
	count := len(spec.Columns)
	if len(groups) < count {
		count = len(groups)
	}
	type mergedRow struct {
		keys   map[string]string
		values []string
	}
	rows := make(map[string]*mergedRow)
	order := make([]string, 0)
	for gi := 0; gi < count; gi++ {
		for _, series := range groups[gi] {
			keys := make(map[string]string, len(spec.On))
			parts := make([]string, 0, len(spec.On))
			ok := true
			for _, key := range spec.On {
				value := series.Labels[key]
				if value == "" {
					ok = false
					break
				}
				keys[key] = value
				parts = append(parts, key+"="+value)
			}
			if !ok {
				continue
			}
			id := strings.Join(parts, "\x00")
			row := rows[id]
			if row == nil {
				row = &mergedRow{keys: keys, values: make([]string, count)}
				rows[id] = row
				order = append(order, id)
			}
			row.values[gi] = mergeValue(spec.Columns[gi], series.Value)
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		left, right := rows[order[i]].keys, rows[order[j]].keys
		for _, key := range spec.On {
			if left[key] != right[key] {
				return left[key] < right[key]
			}
		}
		return order[i] < order[j]
	})
	merged := make([]Series, 0, len(order))
	for _, id := range order {
		row := rows[id]
		labels := make(map[string]string, len(row.keys)+count)
		for key, value := range row.keys {
			labels[key] = value
		}
		for i := 0; i < count; i++ {
			labels[spec.Columns[i].Name] = row.values[i]
		}
		merged = append(merged, Series{
			Name:   row.keys[spec.On[0]],
			Labels: labels,
			Color:  palette[len(merged)%len(palette)],
		})
	}
	return merged
}

func mergeValue(column MergeColumn, value float64) string {
	if mapping, ok := mappingFor(column.Mappings, value); ok {
		return mapping.Text
	}
	return formatValue(column.Unit, value)
}

func (s *Service) options(ctx context.Context) ([]string, []string) {
	s.optsMu.Lock()
	defer s.optsMu.Unlock()
	now := s.now()
	if s.opts.at.IsZero() || now.Sub(s.opts.at) > 5*time.Minute {
		qctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		nodes, _ := s.labelValues(qctx, `count by (node) (kube_node_info{node!=""})`, "node")
		namespaces, _ := s.labelValues(qctx, `count by (namespace) (kube_pod_info{namespace!=""})`, "namespace")
		cancel()
		if len(nodes) > 0 || len(namespaces) > 0 || s.opts.at.IsZero() {
			s.opts = optionsCache{nodes: nodes, namespaces: namespaces, at: now}
		}
	}
	return s.opts.nodes, s.opts.namespaces
}

func (s *Service) labelValues(ctx context.Context, expr, label string) ([]string, error) {
	samples, err := s.Prom.Query(ctx, expr)
	if err != nil {
		return nil, err
	}
	values := make([]string, 0, len(samples))
	for _, sample := range samples {
		if v := sample.Labels[label]; v != "" {
			values = append(values, v)
		}
	}
	sort.Strings(values)
	return values, nil
}

func sortSeries(pd PanelData) {
	switch pd.Panel.Kind {
	case "bargauge":
		if len(pd.Panel.Mappings) > 0 {
			sort.SliceStable(pd.Series, func(i, j int) bool { return pd.Series[i].Name < pd.Series[j].Name })
			return
		}
		sort.SliceStable(pd.Series, func(i, j int) bool { return pd.Series[i].Value > pd.Series[j].Value })
	case "stat", "gauge":
		sort.SliceStable(pd.Series, func(i, j int) bool { return pd.Series[i].Name < pd.Series[j].Name })
	}
}

func seriesColor(p Panel, name string, labels map[string]string, idx int, v float64) string {
	if m, ok := mappingFor(p.Mappings, v); ok && m.Color != "" {
		return m.Color
	}
	if ov, ok := p.Overrides[name]; ok && ov.Color != "" {
		return ov.Color
	}
	for _, key := range []string{"node", "job"} {
		if val := labels[key]; val != "" {
			if ov, ok := p.Overrides[val]; ok && ov.Color != "" {
				return ov.Color
			}
		}
	}
	if p.ColorMode == "fixed" && p.FixedColor != "" {
		return p.FixedColor
	}
	if p.Kind != "timeseries" && len(p.Thresholds) > 0 && !math.IsNaN(v) {
		if c := thresholdColor(p.Thresholds, v, ""); c != "" {
			return c
		}
	}
	if p.FixedColor != "" {
		return p.FixedColor
	}
	return palette[idx%len(palette)]
}

func displayName(p Panel, name string, labels map[string]string) string {
	if ov, ok := p.Overrides[name]; ok && ov.DisplayName != "" {
		return ov.DisplayName
	}
	for _, key := range []string{"job", "node"} {
		if val := labels[key]; val != "" {
			if ov, ok := p.Overrides[val]; ok && ov.DisplayName != "" {
				return ov.DisplayName
			}
		}
	}
	return name
}

func lastPointValue(points []Point) float64 {
	for i := len(points) - 1; i >= 0; i-- {
		if !math.IsNaN(points[i].V) {
			return points[i].V
		}
	}
	return math.NaN()
}

var legendVar = regexp.MustCompile(`\{\{\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*\}\}`)

func legendName(format string, labels map[string]string) string {
	if format == "" {
		return preferredLabel(labels)
	}
	out := legendVar.ReplaceAllStringFunc(format, func(m string) string {
		sub := legendVar.FindStringSubmatch(m)
		if len(sub) < 2 {
			return ""
		}
		return labels[sub[1]]
	})
	return strings.TrimSpace(out)
}

func preferredLabel(labels map[string]string) string {
	for _, key := range []string{"node", "pod", "deployment", "collector", "instance", "namespace"} {
		if v := labels[key]; v != "" {
			return v
		}
	}
	return ""
}

func substituteQuery(expr string, f Filters) string {
	expr = strings.ReplaceAll(expr, "$node", regexFor(f.Node))
	expr = strings.ReplaceAll(expr, "$namespace", regexFor(f.Namespace))
	expr = strings.ReplaceAll(expr, "$__rate_interval", "5m")
	return expr
}

func regexFor(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "$__all" || strings.EqualFold(value, "all") {
		return ".*"
	}
	parts := strings.Split(value, ",")
	quoted := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			quoted = append(quoted, regexp.QuoteMeta(part))
		}
	}
	if len(quoted) == 0 {
		return ".*"
	}
	if len(quoted) == 1 {
		return quoted[0]
	}
	return "(" + strings.Join(quoted, "|") + ")"
}

func filtersFromRequest(r *http.Request) Filters {
	q := r.URL.Query()
	return Filters{Node: q.Get("node"), Namespace: q.Get("namespace")}
}
