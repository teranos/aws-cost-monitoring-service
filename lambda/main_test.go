package main

import (
	"encoding/json"
	"testing"
	"time"

	awscostv1 "github.com/teranos/aws-cost-monitoring-service/awscost/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func at(t *testing.T, said string) time.Time {
	t.Helper()
	when, err := time.Parse(time.RFC3339, said)
	if err != nil {
		t.Fatal(err)
	}
	return when
}

func charged(t *testing.T, began string, rows ...*awscostv1.Row) *awscostv1.Hour {
	t.Helper()
	start := at(t, began)
	return &awscostv1.Hour{
		PeriodStart: timestamppb.New(start),
		PeriodEnd:   timestamppb.New(start.Add(time.Hour)),
		Granularity: "HOURLY",
		Rows:        rows,
	}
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
	s3 := &awscostv1.Row{Service: "Amazon Simple Storage Service", CostUsd: "0.01"}
	filled, empty := byDay([]*awscostv1.Hour{
		charged(t, "2026-12-25T23:00:00Z", s3),
		charged(t, "2026-12-26T00:00:00Z", s3),
		charged(t, "2026-12-26T01:00:00Z"),
		charged(t, "2026-12-26T02:00:00Z", s3),
	})
	if empty != 1 {
		t.Errorf("%d hours were empty", empty)
	}
	if len(filled) != 2 || len(filled["2026/12/25.json"].GetHours()) != 1 || len(filled["2026/12/26.json"].GetHours()) != 2 {
		t.Errorf("the days are %v", filled)
	}
}

func TestADayIsWrittenUnderTheNamesTheProtoGives(t *testing.T) {
	day := &awscostv1.Day{Hours: []*awscostv1.Hour{charged(t, "2026-12-26T00:00:00Z", &awscostv1.Row{
		Service: "Amazon Simple Storage Service", UsageType: "EUC1-Requests-Tier1",
		CostUsd: "0.0000054", Quantity: "1", Unit: "Requests",
	})}}
	body, err := file.Marshal(day)
	if err != nil {
		t.Fatal(err)
	}

	var names map[string][]map[string]any
	if err := json.Unmarshal(body, &names); err != nil {
		t.Fatalf("%v in %s", err, body)
	}
	hour := names["hours"][0]
	for _, name := range []string{"period_start", "period_end", "granularity", "estimated", "rows"} {
		if _, has := hour[name]; !has {
			t.Errorf("an hour has no %s in %s", name, body)
		}
	}
	if hour["period_start"] != "2026-12-26T00:00:00Z" {
		t.Errorf("period_start is %v", hour["period_start"])
	}

	read := &awscostv1.Day{}
	if err := protojson.Unmarshal(body, read); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(day, read) {
		t.Errorf("read back %v, wrote %v", read, day)
	}
}
