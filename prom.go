package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Sample struct {
	Labels map[string]string
	Value  float64
}

type Point struct {
	T int64
	V float64
}

type RangeSeries struct {
	Labels map[string]string
	Points []Point
}

type PromClient struct {
	BaseURL string
	HTTP    *http.Client
}

type promEnvelope struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Data   struct {
		ResultType string            `json:"resultType"`
		Result     []json.RawMessage `json:"result"`
	} `json:"data"`
}

type promVectorResult struct {
	Metric map[string]string `json:"metric"`
	Value  []json.RawMessage `json:"value"`
}

type promMatrixResult struct {
	Metric map[string]string   `json:"metric"`
	Values [][]json.RawMessage `json:"values"`
}

func (c *PromClient) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *PromClient) endpoint(path string) string {
	return strings.TrimRight(c.BaseURL, "/") + path
}

func (c *PromClient) get(ctx context.Context, path string, params url.Values, out io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint(path)+"?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("prometheus %s: HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	_, err = io.Copy(out, resp.Body)
	return err
}

func (c *PromClient) Query(ctx context.Context, expr string) ([]Sample, error) {
	var buf strings.Builder
	if err := c.get(ctx, "/api/v1/query", url.Values{"query": {expr}}, &buf); err != nil {
		return nil, err
	}
	return parseVector(strings.NewReader(buf.String()))
}

func (c *PromClient) QueryRange(ctx context.Context, expr string, start, end time.Time, step time.Duration) ([]RangeSeries, error) {
	params := url.Values{
		"query": {expr},
		"start": {strconv.FormatInt(start.Unix(), 10)},
		"end":   {strconv.FormatInt(end.Unix(), 10)},
		"step":  {strconv.FormatInt(int64(step/time.Second), 10)},
	}
	var buf strings.Builder
	if err := c.get(ctx, "/api/v1/query_range", params, &buf); err != nil {
		return nil, err
	}
	return parseMatrix(strings.NewReader(buf.String()))
}

func decodeEnvelope(r io.Reader) (*promEnvelope, error) {
	var env promEnvelope
	if err := json.NewDecoder(r).Decode(&env); err != nil {
		return nil, fmt.Errorf("prometheus: %w", err)
	}
	if env.Status != "success" {
		if env.Error != "" {
			return nil, fmt.Errorf("prometheus: %s", env.Error)
		}
		return nil, fmt.Errorf("prometheus: unexpected response status %q", env.Status)
	}
	return &env, nil
}

func parseVector(r io.Reader) ([]Sample, error) {
	env, err := decodeEnvelope(r)
	if err != nil {
		return nil, err
	}
	out := make([]Sample, 0, len(env.Data.Result))
	for _, raw := range env.Data.Result {
		var item promVectorResult
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, fmt.Errorf("prometheus vector: %w", err)
		}
		if len(item.Value) < 2 {
			continue
		}
		v, err := rawFloat(item.Value[1])
		if err != nil {
			return nil, fmt.Errorf("prometheus vector value: %w", err)
		}
		out = append(out, Sample{Labels: item.Metric, Value: v})
	}
	return out, nil
}

func parseMatrix(r io.Reader) ([]RangeSeries, error) {
	env, err := decodeEnvelope(r)
	if err != nil {
		return nil, err
	}
	out := make([]RangeSeries, 0, len(env.Data.Result))
	for _, raw := range env.Data.Result {
		var item promMatrixResult
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, fmt.Errorf("prometheus matrix: %w", err)
		}
		series := RangeSeries{Labels: item.Metric}
		for _, pair := range item.Values {
			if len(pair) < 2 {
				continue
			}
			ts, err := rawFloat(pair[0])
			if err != nil {
				return nil, fmt.Errorf("prometheus timestamp: %w", err)
			}
			v, err := rawFloat(pair[1])
			if err != nil {
				return nil, fmt.Errorf("prometheus value: %w", err)
			}
			series.Points = append(series.Points, Point{T: int64(ts), V: v})
		}
		out = append(out, series)
	}
	return out, nil
}

func rawFloat(raw json.RawMessage) (float64, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strconv.ParseFloat(s, 64)
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil {
		return 0, err
	}
	return f, nil
}
