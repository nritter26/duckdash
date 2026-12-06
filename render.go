package main

import (
	"embed"
	"fmt"
	"html/template"
	"math"
	"sort"
	"strconv"
	"strings"
)

//go:embed templates/*.html
var templateFS embed.FS

type Renderer struct {
	tmpl *template.Template
}

type TableRow struct {
	Cells []string
}

func NewRenderer() (*Renderer, error) {
	funcs := template.FuncMap{
		"panelTag": panelTag,
	}
	tmpl, err := template.New("dashboard").Funcs(funcs).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Renderer{tmpl: tmpl}, nil
}

func (r *Renderer) Fragment(data *DashboardData) (string, error) {
	var b strings.Builder
	if err := r.tmpl.ExecuteTemplate(&b, "dash", data); err != nil {
		return "", err
	}
	return b.String(), nil
}

func (r *Renderer) Page(data *DashboardData) (string, error) {
	var b strings.Builder
	if err := r.tmpl.ExecuteTemplate(&b, "page", data); err != nil {
		return "", err
	}
	return b.String(), nil
}

func panelTag(kind string) string {
	switch kind {
	case "stat":
		return "STAT"
	case "bargauge":
		return "BARS"
	case "gauge":
		return "GAUGE"
	case "timeseries":
		return "CHART"
	case "table":
		return "TABLE"
	default:
		return strings.ToUpper(kind)
	}
}

func (pd PanelData) EmptyText() string {
	if pd.Panel.Kind == "stat" && pd.Panel.NoValue != "" {
		return pd.Panel.NoValue
	}
	if pd.Panel.Empty != "" {
		return pd.Panel.Empty
	}
	return "NO DATA"
}

func (pd PanelData) DisplayValue(s Series) string {
	if pd.Panel.TextMode == "name" {
		if s.Name == "" {
			return "--"
		}
		return s.Name
	}
	if m, ok := mappingFor(pd.Panel.Mappings, s.Value); ok {
		return m.Text
	}
	return formatValue(pd.Panel.Unit, s.Value)
}

func (pd PanelData) LastValue(s Series) string {
	if len(s.Points) > 0 {
		return formatValue(pd.Panel.Unit, lastPointValue(s.Points))
	}
	return formatValue(pd.Panel.Unit, s.Value)
}

func (pd PanelData) BarWidth(s Series) int {
	max := 0.0
	if pd.Panel.Max != nil && *pd.Panel.Max > 0 && *pd.Panel.Max <= 10 {
		max = *pd.Panel.Max
	}
	if max <= 0 {
		for _, item := range pd.Series {
			if item.Value > max {
				max = item.Value
			}
		}
		max *= 1.15
	}
	if max <= 0 {
		return 0
	}
	width := s.Value / max * 100
	if width < 0 {
		width = 0
	}
	if width > 100 {
		width = 100
	}
	if s.Value > 0 && width < 2 {
		width = 2
	}
	return int(width + 0.5)
}

func (pd PanelData) GaugeWidth(s Series) int {
	min := 0.0
	if pd.Panel.Min != nil {
		min = *pd.Panel.Min
	}
	max := 1.0
	if pd.Panel.Max != nil && *pd.Panel.Max > min {
		max = *pd.Panel.Max
	}
	if max <= min {
		return 0
	}
	width := (s.Value - min) / (max - min) * 100
	if width < 0 {
		width = 0
	}
	if width > 100 {
		width = 100
	}
	return int(width + 0.5)
}

func (pd PanelData) TableColumns() []string {
	p := pd.Panel
	if len(p.Columns) > 0 {
		cols := make([]string, 0, len(p.Columns)+1)
		for _, c := range p.Columns {
			if !containsString(p.Excludes, c) {
				cols = append(cols, c)
			}
		}
		if !containsString(cols, "Value") && !containsString(p.Excludes, "Value") {
			cols = append(cols, "Value")
		}
		return cols
	}

	preferred := []string{"namespace", "pod", "deployment", "container", "node", "reason", "condition", "phase", "status"}
	present := map[string]bool{}
	for _, s := range pd.Series {
		for k := range s.Labels {
			present[k] = true
		}
	}
	cols := make([]string, 0, len(preferred)+1)
	for _, k := range preferred {
		if present[k] {
			cols = append(cols, k)
		}
	}
	rest := make([]string, 0)
	for k := range present {
		if containsString(cols, k) || noisyLabel(k) {
			continue
		}
		rest = append(rest, k)
	}
	sort.Strings(rest)
	cols = append(cols, rest...)
	if !containsString(cols, "Value") {
		cols = append(cols, "Value")
	}
	return cols
}

func (pd PanelData) TableHeaders() []string {
	cols := pd.TableColumns()
	out := make([]string, len(cols))
	for i, c := range cols {
		if name, ok := pd.Panel.Renames[c]; ok && name != "" {
			out[i] = name
			continue
		}
		out[i] = prettyKey(c)
	}
	return out
}

func (pd PanelData) TableRows() []TableRow {
	cols := pd.TableColumns()
	rows := make([]TableRow, 0, len(pd.Series))
	for i, s := range pd.Series {
		if i >= 50 {
			break
		}
		cells := make([]string, len(cols))
		for j, c := range cols {
			if c == "Value" {
				cells[j] = formatValue(pd.Panel.Unit, s.Value)
			} else {
				cells[j] = s.Labels[c]
			}
		}
		rows = append(rows, TableRow{Cells: cells})
	}
	return rows
}

func noisyLabel(key string) bool {
	switch key {
	case "__name__", "instance", "job", "cluster", "uid", "host_ip", "unit", "resource":
		return true
	}
	return false
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func (pd PanelData) Chart() template.HTML {
	p := pd.Panel
	if len(pd.Series) == 0 {
		return ""
	}
	const width, height = 300.0, 84.0
	n := 0
	for _, s := range pd.Series {
		if len(s.Points) > n {
			n = len(s.Points)
		}
	}
	if n == 0 {
		return ""
	}

	yMin := 0.0
	if p.Min != nil {
		yMin = *p.Min
	}
	stacked := p.Stacking == "normal" && n > 1
	dataMax := yMin
	if stacked {
		totals := make([]float64, n)
		for _, s := range pd.Series {
			for i, pt := range s.Points {
				if i < n && !math.IsNaN(pt.V) {
					totals[i] += pt.V
				}
			}
		}
		for _, v := range totals {
			if v > dataMax {
				dataMax = v
			}
		}
	} else {
		for _, s := range pd.Series {
			for _, pt := range s.Points {
				if !math.IsNaN(pt.V) && pt.V > dataMax {
					dataMax = pt.V
				}
			}
		}
	}
	yMax := dataMax * 1.15
	if dataMax <= yMin {
		yMax = yMin + 1
	}
	if p.SoftMax != nil && *p.SoftMax > yMax {
		yMax = *p.SoftMax
	}
	if p.Max != nil && *p.Max > yMin {
		if dataMax <= *p.Max {
			yMax = *p.Max
		} else {
			yMax = dataMax * 1.05
		}
	}
	if yMax <= yMin {
		yMax = yMin + 1
	}

	var b strings.Builder
	b.WriteString(`<svg class="chart" viewBox="0 0 300 84" preserveAspectRatio="none" aria-hidden="true"><defs>`)
	alpha := "0.28"
	if len(pd.Series) > 4 {
		alpha = "0.13"
	}
	for i, s := range pd.Series {
		fmt.Fprintf(&b, `<linearGradient id="%s" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="%s" stop-opacity="%s"/><stop offset="1" stop-color="%s" stop-opacity="0"/></linearGradient>`,
			chartID(p.ID, i), s.Color, alpha, s.Color)
	}
	b.WriteString(`</defs>`)

	for _, frac := range []float64{0.25, 0.5, 0.75} {
		y := height * frac
		fmt.Fprintf(&b, `<line x1="0" y1="%.1f" x2="%.0f" y2="%.1f" stroke="rgba(61,220,255,0.14)" stroke-width="1"/>`, y, width, y)
	}
	for _, frac := range []float64{0.25, 0.5, 0.75} {
		x := width * frac
		fmt.Fprintf(&b, `<line x1="%.1f" y1="0" x2="%.1f" y2="%.0f" stroke="rgba(157,77,255,0.12)" stroke-width="1"/>`, x, x, height)
	}
	for _, st := range p.Thresholds {
		if st.Value == nil || *st.Value <= yMin || *st.Value >= yMax {
			continue
		}
		y := chartY(*st.Value, yMin, yMax, height)
		fmt.Fprintf(&b, `<line x1="0" y1="%.1f" x2="%.0f" y2="%.1f" stroke="%s" stroke-opacity="0.55" stroke-width="1" stroke-dasharray="3 3"/>`, y, width, y, st.Color)
	}

	if n == 1 {
		for _, s := range pd.Series {
			if len(s.Points) == 0 || math.IsNaN(s.Points[0].V) {
				continue
			}
			y := chartY(s.Points[0].V, yMin, yMax, height)
			fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="2" fill="%s"/>`, width/2, y, s.Color)
		}
		b.WriteString(`</svg>`)
		return template.HTML(b.String())
	}

	if stacked {
		prev := make([]float64, n)
		for i, s := range pd.Series {
			upper := make([]float64, n)
			for j := 0; j < n; j++ {
				v := 0.0
				if j < len(s.Points) && !math.IsNaN(s.Points[j].V) {
					v = s.Points[j].V
				}
				upper[j] = prev[j] + v
			}
			var band, line strings.Builder
			for j := 0; j < n; j++ {
				x := chartX(j, n, width)
				y := chartY(upper[j], yMin, yMax, height)
				if j == 0 {
					fmt.Fprintf(&band, "M%.1f %.1f", x, y)
					fmt.Fprintf(&line, "M%.1f %.1f", x, y)
				} else {
					fmt.Fprintf(&band, " L%.1f %.1f", x, y)
					fmt.Fprintf(&line, " L%.1f %.1f", x, y)
				}
			}
			for j := n - 1; j >= 0; j-- {
				x := chartX(j, n, width)
				y := chartY(prev[j], yMin, yMax, height)
				fmt.Fprintf(&band, " L%.1f %.1f", x, y)
			}
			band.WriteString(" Z")
			fmt.Fprintf(&b, `<path d="%s" fill="%s" fill-opacity="0.30" stroke="none"/>`, band.String(), s.Color)
			fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="%s" stroke-width="1.2" stroke-linejoin="round" vector-effect="non-scaling-stroke"/>`, line.String(), s.Color)
			prev = upper
			_ = i
		}
	} else {
		for i, s := range pd.Series {
			if len(s.Points) == 0 {
				continue
			}
			var area, line strings.Builder
			firstX, lastX, lastY := 0.0, 0.0, 0.0
			started := false
			continuous := false
			hasPoint := false
			for j, pt := range s.Points {
				if math.IsNaN(pt.V) {
					continuous = false
					continue
				}
				x := chartX(j, n, width)
				y := chartY(pt.V, yMin, yMax, height)
				if !started {
					firstX = x
					fmt.Fprintf(&area, "M%.1f %.1f", x, y)
					started = true
				} else {
					fmt.Fprintf(&area, " L%.1f %.1f", x, y)
				}
				if !continuous {
					fmt.Fprintf(&line, "M%.1f %.1f", x, y)
					continuous = true
				} else {
					fmt.Fprintf(&line, " L%.1f %.1f", x, y)
				}
				hasPoint = true
				lastX, lastY = x, y
			}
			if !hasPoint {
				continue
			}
			fmt.Fprintf(&area, " L%.1f %.1f L%.1f %.1f Z", lastX, height, firstX, height)
			fmt.Fprintf(&b, `<path d="%s" fill="url(#%s)" stroke="none"/>`, area.String(), chartID(p.ID, i))
			fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="%s" stroke-width="1.5" stroke-linejoin="round" vector-effect="non-scaling-stroke"/>`, line.String(), s.Color)
			fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="1.8" fill="%s"/>`, lastX, lastY, s.Color)
		}
	}

	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

func chartID(panelID string, index int) string {
	id := strings.ReplaceAll(panelID, "panel-", "p")
	return "g-" + id + "-" + strconv.Itoa(index)
}

func chartX(i, n int, width float64) float64 {
	if n <= 1 {
		return width / 2
	}
	return float64(i) / float64(n-1) * width
}

func chartY(v, yMin, yMax, height float64) float64 {
	y := height - (v-yMin)/(yMax-yMin)*height
	if y < 0 {
		return 0
	}
	if y > height {
		return height
	}
	return y
}
