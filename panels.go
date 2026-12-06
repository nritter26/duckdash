package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed panels.json
var panelsJSON []byte

type Query struct {
	Expr   string `json:"expr"`
	Legend string `json:"legend"`
}

type Threshold struct {
	Value *float64 `json:"value"`
	Color string   `json:"color"`
}

type Mapping struct {
	Value string `json:"value"`
	Text  string `json:"text"`
	Color string `json:"color"`
}

type Override struct {
	Color       string `json:"color"`
	DisplayName string `json:"displayName"`
}

type MergeColumn struct {
	Name     string    `json:"name"`
	Unit     string    `json:"unit"`
	Mappings []Mapping `json:"mappings"`
}

type MergeSpec struct {
	On      []string      `json:"on"`
	Columns []MergeColumn `json:"columns"`
}

type Panel struct {
	ID         string              `json:"id"`
	Title      string              `json:"title"`
	Desc       string              `json:"desc"`
	Kind       string              `json:"kind"`
	Queries    []Query             `json:"queries"`
	Unit       string              `json:"unit"`
	Min        *float64            `json:"min"`
	Max        *float64            `json:"max"`
	SoftMax    *float64            `json:"softMax"`
	Thresholds []Threshold         `json:"thresholds"`
	ColorMode  string              `json:"colorMode"`
	FixedColor string              `json:"fixedColor"`
	Mappings   []Mapping           `json:"mappings"`
	Overrides  map[string]Override `json:"overrides"`
	TextMode   string              `json:"textMode"`
	FillMode   string              `json:"fillMode"`
	NoValue    string              `json:"noValue"`
	Stacking   string              `json:"stacking"`
	Columns    []string            `json:"columns"`
	Renames    map[string]string   `json:"renames"`
	Excludes   []string            `json:"excludes"`
	Empty      string              `json:"empty"`
	Span       int                 `json:"span"`
	Merge      *MergeSpec          `json:"merge,omitempty"`
}

type Section struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Panels []Panel `json:"panels"`
}

type DashboardSpec struct {
	Sections []Section `json:"sections"`
}

func LoadSpec() (*DashboardSpec, error) {
	var spec DashboardSpec
	if err := json.Unmarshal(panelsJSON, &spec); err != nil {
		return nil, fmt.Errorf("load panels: %w", err)
	}
	if len(spec.Sections) == 0 {
		return nil, fmt.Errorf("load panels: no sections")
	}
	return &spec, nil
}
