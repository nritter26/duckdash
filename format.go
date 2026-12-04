package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func formatValue(unit string, v float64) string {
	if math.IsNaN(v) {
		return "--"
	}
	if math.IsInf(v, 1) {
		return "∞"
	}
	if math.IsInf(v, -1) {
		return "-∞"
	}
	switch unit {
	case "percentunit":
		return formatPercent(v * 100)
	case "percent":
		return formatPercent(v)
	case "bytes":
		return formatBytes(v, "")
	case "Bps":
		return formatBytes(v, "/s")
	case "cores":
		return trimFloat(v, 2)
	case "celsius":
		return fmt.Sprintf("%.0f°C", v)
	case "s":
		return humanDuration(v)
	case "mvolt":
		if math.Abs(v) >= 1000 {
			return fmt.Sprintf("%.2f V", v/1000)
		}
		return fmt.Sprintf("%.0f mV", v)
	case "mamp":
		if math.Abs(v) >= 1000 {
			return fmt.Sprintf("%.2f A", v/1000)
		}
		return fmt.Sprintf("%.0f mA", v)
	case "MHz":
		if math.Abs(v) >= 1000 {
			return fmt.Sprintf("%.1f GHz", v/1000)
		}
		return fmt.Sprintf("%.0f MHz", v)
	default:
		return formatNumber(v)
	}
}

func formatPercent(v float64) string {
	if math.Abs(v) < 10 {
		return trimFloat(v, 1) + "%"
	}
	return fmt.Sprintf("%.0f%%", v)
}

func formatNumber(v float64) string {
	abs := math.Abs(v)
	switch {
	case v == 0:
		return "0"
	case abs >= 100:
		return fmt.Sprintf("%.0f", v)
	case abs >= 10:
		return trimFloat(v, 1)
	case abs >= 1:
		return trimFloat(v, 2)
	default:
		return trimFloat(v, 3)
	}
}

func trimFloat(v float64, decimals int) string {
	s := strconv.FormatFloat(v, 'f', decimals, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}

func formatBytes(v float64, suffix string) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	abs := math.Abs(v)
	i := 0
	for abs >= 1024 && i < len(units)-1 {
		abs /= 1024
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f %s%s", v, units[i], suffix)
	}
	return fmt.Sprintf("%.1f %s%s", v, units[i], suffix)
}

func humanDuration(seconds float64) string {
	if seconds < 0 || math.IsNaN(seconds) {
		return "0s"
	}
	s := int64(seconds)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm", s/60)
	case s < 86400:
		return fmt.Sprintf("%dh %dm", s/3600, (s%3600)/60)
	default:
		return fmt.Sprintf("%dd %dh", s/86400, (s%86400)/3600)
	}
}

func thresholdColor(steps []Threshold, v float64, fallback string) string {
	color := fallback
	for _, st := range steps {
		if st.Value == nil {
			color = st.Color
			continue
		}
		if *st.Value <= v {
			color = st.Color
		}
	}
	return color
}

func mappingFor(mappings []Mapping, v float64) (Mapping, bool) {
	key := strconv.FormatFloat(v, 'f', -1, 64)
	for _, m := range mappings {
		if m.Value == key {
			return m, true
		}
	}
	return Mapping{}, false
}

func prettyKey(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
