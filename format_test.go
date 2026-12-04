package main

import (
	"math"
	"testing"
)

func TestFormatValue(t *testing.T) {
	cases := []struct {
		unit string
		v    float64
		want string
	}{
		{"none", 7, "7"},
		{"none", 7.25, "7.25"},
		{"none", 123.6, "124"},
		{"short", 12.34, "12.3"},
		{"percentunit", 0.423, "42%"},
		{"percentunit", 0.0042, "0.4%"},
		{"percentunit", 1, "100%"},
		{"percent", 42.6, "43%"},
		{"bytes", 0, "0 B"},
		{"bytes", 1024, "1.0 KiB"},
		{"bytes", 1536, "1.5 KiB"},
		{"bytes", 5 * 1024 * 1024 * 1024, "5.0 GiB"},
		{"Bps", 2312.6, "2.3 KiB/s"},
		{"cores", 0.0179, "0.02"},
		{"cores", 1.5, "1.5"},
		{"celsius", 42.4, "42°C"},
		{"s", 42, "42s"},
		{"s", 3725, "1h 2m"},
		{"s", 90061, "1d 1h"},
		{"mvolt", 4100, "4.10 V"},
		{"mvolt", 950, "950 mV"},
		{"mamp", 123.4, "123 mA"},
		{"mamp", 1250, "1.25 A"},
		{"MHz", 1800, "1.8 GHz"},
		{"MHz", 800, "800 MHz"},
		{"none", math.NaN(), "--"},
		{"none", math.Inf(1), "∞"},
		{"none", math.Inf(-1), "-∞"},
		{"unknown-unit", 3, "3"},
	}
	for _, c := range cases {
		got := formatValue(c.unit, c.v)
		if got != c.want {
			t.Errorf("formatValue(%q, %v) = %q, want %q", c.unit, c.v, got, c.want)
		}
	}
}

func TestThresholdColor(t *testing.T) {
	zero, seven, nine := 0.0, 0.7, 0.9
	steps := []Threshold{
		{Value: nil, Color: "#111111"},
		{Value: &zero, Color: "#222222"},
		{Value: &seven, Color: "#333333"},
		{Value: &nine, Color: "#444444"},
	}
	cases := []struct {
		v    float64
		want string
	}{
		{-1, "#111111"},
		{0, "#222222"},
		{0.5, "#222222"},
		{0.7, "#333333"},
		{0.95, "#444444"},
	}
	for _, c := range cases {
		if got := thresholdColor(steps, c.v, "fallback"); got != c.want {
			t.Errorf("thresholdColor(%v) = %q, want %q", c.v, got, c.want)
		}
	}
	if got := thresholdColor(nil, 1, "#abcdef"); got != "#abcdef" {
		t.Errorf("empty steps fallback = %q", got)
	}
}

func TestMappingFor(t *testing.T) {
	m := []Mapping{{Value: "0", Text: "DOWN", Color: "#f00"}, {Value: "1", Text: "UP", Color: "#0f0"}}
	got, ok := mappingFor(m, 1)
	if !ok || got.Text != "UP" || got.Color != "#0f0" {
		t.Fatalf("mappingFor(1) = %+v, %v", got, ok)
	}
	if _, ok := mappingFor(m, 5); ok {
		t.Fatal("mappingFor(5) should not match")
	}
}

func TestHumanDuration(t *testing.T) {
	cases := map[float64]string{
		0:     "0s",
		42:    "42s",
		3725:  "1h 2m",
		90061: "1d 1h",
	}
	for v, want := range cases {
		if got := humanDuration(v); got != want {
			t.Errorf("humanDuration(%v) = %q, want %q", v, got, want)
		}
	}
}
