package main

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseVector(t *testing.T) {
	body := `{"status":"success","data":{"resultType":"vector","result":[
		{"metric":{"node":"a"},"value":[1700000000.123,"1.5"]},
		{"metric":{"node":"b"},"value":[1700000000.123,"NaN"]}
	]}}`
	samples, err := parseVector(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 2 {
		t.Fatalf("got %d samples", len(samples))
	}
	if samples[0].Labels["node"] != "a" || samples[0].Value != 1.5 {
		t.Errorf("sample 0 = %+v", samples[0])
	}
	if !math.IsNaN(samples[1].Value) {
		t.Errorf("sample 1 value = %v, want NaN", samples[1].Value)
	}
}

func TestParseMatrix(t *testing.T) {
	body := `{"status":"success","data":{"resultType":"matrix","result":[
		{"metric":{"node":"a"},"values":[[1700000000,"1"],[1700000300,"2"],[1700000600,"NaN"]]}
	]}}`
	series, err := parseMatrix(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 1 || len(series[0].Points) != 3 {
		t.Fatalf("series = %+v", series)
	}
	if series[0].Points[1].V != 2 {
		t.Errorf("point 1 = %+v", series[0].Points[1])
	}
	if !math.IsNaN(series[0].Points[2].V) {
		t.Errorf("point 2 = %+v, want NaN", series[0].Points[2])
	}
}

func TestPromStatusError(t *testing.T) {
	body := `{"status":"error","errorType":"bad_data","error":"bad query"}`
	if _, err := parseVector(strings.NewReader(body)); err == nil || !strings.Contains(err.Error(), "bad query") {
		t.Fatalf("err = %v", err)
	}
}

func TestQueryBuildsRequest(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" {
			t.Errorf("path = %s", r.URL.Path)
		}
		gotQuery = r.URL.Query().Get("query")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1,"2"]}]}}`))
	}))
	defer srv.Close()

	c := &PromClient{BaseURL: srv.URL, HTTP: srv.Client()}
	samples, err := c.Query(context.Background(), `up{job="x"}`)
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery != `up{job="x"}` {
		t.Errorf("query param = %q", gotQuery)
	}
	if len(samples) != 1 || samples[0].Value != 2 {
		t.Errorf("samples = %+v", samples)
	}
}

func TestQueryRangeBuildsParams(t *testing.T) {
	var gotStart, gotEnd, gotStep, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query_range" {
			t.Errorf("path = %s", r.URL.Path)
		}
		q := r.URL.Query()
		gotQuery, gotStart, gotEnd, gotStep = q.Get("query"), q.Get("start"), q.Get("end"), q.Get("step")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[]}}`))
	}))
	defer srv.Close()

	start := time.Unix(1700000000, 0)
	end := time.Unix(1700003600, 0)
	c := &PromClient{BaseURL: srv.URL, HTTP: srv.Client()}
	if _, err := c.QueryRange(context.Background(), "rate(x[5m])", start, end, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	if gotQuery != "rate(x[5m])" {
		t.Errorf("query = %q", gotQuery)
	}
	if gotStart != "1700000000" || gotEnd != "1700003600" || gotStep != "300" {
		t.Errorf("start=%s end=%s step=%s", gotStart, gotEnd, gotStep)
	}
}

func TestPromHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := &PromClient{BaseURL: srv.URL, HTTP: srv.Client()}
	if _, err := c.Query(context.Background(), "up"); err == nil {
		t.Fatal("expected error")
	}
}
