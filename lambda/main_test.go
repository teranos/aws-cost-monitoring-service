package main

import (
	"testing"
	"time"
)

func at(t *testing.T, said string) time.Time {
	t.Helper()
	when, err := time.Parse(time.RFC3339, said)
	if err != nil {
		t.Fatal(err)
	}
	return when
}

func TestARunReadsWholeDays(t *testing.T) {
	start, end := window(at(t, "2026-12-26T06:00:23Z"), 2)
	if got := start.Format(time.RFC3339); got != "2026-12-24T00:00:00Z" {
		t.Errorf("start is %s", got)
	}
	if got := end.Format(time.RFC3339); got != "2026-12-26T06:00:00Z" {
		t.Errorf("end is %s", got)
	}
}

func TestAnHourGoesToTheDayItBeganIn(t *testing.T) {
	charged := []row{{Service: "Amazon Simple Storage Service", CostUSD: "0.01"}}
	filled, empty := byDay([]hour{
		{Start: at(t, "2026-12-25T23:00:00Z"), Rows: charged},
		{Start: at(t, "2026-12-26T00:00:00Z"), Rows: charged},
		{Start: at(t, "2026-12-26T01:00:00Z")},
		{Start: at(t, "2026-12-26T02:00:00Z"), Rows: charged},
	})
	if empty != 1 {
		t.Errorf("%d hours were empty", empty)
	}
	if len(filled) != 2 || len(filled["2026/12/25.json"]) != 1 || len(filled["2026/12/26.json"]) != 2 {
		t.Errorf("the days are %v", filled)
	}
}
