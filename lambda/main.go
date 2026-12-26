// 「[Fable 5.2] The lambda reads what AWS charged over the last days, hour by hour, and」
// 「[Fable 5.2] writes each day to an S3 bucket.」
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/costexplorer"
	cetypes "github.com/aws/aws-sdk-go-v2/service/costexplorer/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type row struct {
	Service   string `json:"service"`
	UsageType string `json:"usage_type"`
	CostUSD   string `json:"cost_usd"`
	Quantity  string `json:"quantity"`
	Unit      string `json:"unit"`
}

type hour struct {
	Start       time.Time `json:"period_start"`
	End         time.Time `json:"period_end"`
	Granularity string    `json:"granularity"`
	Estimated   bool      `json:"estimated"`
	Rows        []row     `json:"rows"`
}

func main() {
	lambda.Start(handle)
}

func handle(ctx context.Context) error {
	bucket := os.Getenv("BUCKET")
	if bucket == "" {
		return fmt.Errorf("BUCKET must be set")
	}
	days, err := strconv.Atoi(os.Getenv("DAYS"))
	if err != nil || days < 1 {
		return fmt.Errorf("DAYS=%q must be a whole number of days, 1 or more", os.Getenv("DAYS"))
	}

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return fmt.Errorf("load AWS config: %w", err)
	}

	start, end := window(time.Now(), days)

	// 「[Opus 5.6] Cost Explorer answers from us-east-1 only, whatever region the function runs in.」
	ce := costexplorer.NewFromConfig(cfg, func(o *costexplorer.Options) { o.Region = "us-east-1" })
	hours, requests, err := costs(ctx, ce, start, end)
	if err != nil {
		return err
	}

	to := s3.NewFromConfig(cfg)
	filled, empty := byDay(hours)
	written := 0
	for _, key := range slices.Sorted(maps.Keys(filled)) {
		if err := put(ctx, to, bucket, key, filled[key]); err != nil {
			return err
		}
		fmt.Printf("wrote %s: %d hours\n", key, len(filled[key]))
		written += len(filled[key])
	}
	fmt.Printf("%s..%s: %d hours written in %d days, %d empty, from %d Cost Explorer requests\n",
		start.Format(time.RFC3339), end.Format(time.RFC3339), written, len(filled), empty, requests)
	return nil
}

// 「[Fable 5.2] Each run reads whole days, and the days before today too, so a day is」
// 「[Fable 5.2] written again once AWS has filled in or revised its hours.」
func window(now time.Time, days int) (start, end time.Time) {
	end = now.UTC().Truncate(time.Hour)
	return end.Truncate(24*time.Hour).AddDate(0, 0, -days), end
}

func costs(ctx context.Context, ce *costexplorer.Client, start, end time.Time) ([]hour, int, error) {
	input := &costexplorer.GetCostAndUsageInput{
		TimePeriod: &cetypes.DateInterval{
			Start: aws.String(start.Format(time.RFC3339)),
			End:   aws.String(end.Format(time.RFC3339)),
		},
		Granularity: cetypes.GranularityHourly,
		Metrics:     []string{"UnblendedCost", "UsageQuantity"},
		GroupBy: []cetypes.GroupDefinition{
			{Type: cetypes.GroupDefinitionTypeDimension, Key: aws.String("SERVICE")},
			{Type: cetypes.GroupDefinitionTypeDimension, Key: aws.String("USAGE_TYPE")},
		},
	}

	var hours []hour
	requests := 0
	for {
		out, err := ce.GetCostAndUsage(ctx, input)
		requests++
		if err != nil {
			return nil, requests, fmt.Errorf("Cost Explorer request %d: %w", requests, err)
		}
		for _, result := range out.ResultsByTime {
			key := aws.ToString(result.TimePeriod.Start)
			hStart, err := time.Parse(time.RFC3339, key)
			if err != nil {
				return nil, requests, fmt.Errorf("Cost Explorer hour start %q: %w", key, err)
			}
			hEnd, err := time.Parse(time.RFC3339, aws.ToString(result.TimePeriod.End))
			if err != nil {
				return nil, requests, fmt.Errorf("Cost Explorer hour end %q: %w",
					aws.ToString(result.TimePeriod.End), err)
			}
			h := hour{Start: hStart, End: hEnd, Granularity: "HOURLY", Estimated: result.Estimated}
			for _, g := range result.Groups {
				if len(g.Keys) != 2 {
					return nil, requests, fmt.Errorf("group at %s has keys %v, want service and usage type", key, g.Keys)
				}
				cost, quantity := g.Metrics["UnblendedCost"], g.Metrics["UsageQuantity"]
				h.Rows = append(h.Rows, row{
					Service:   g.Keys[0],
					UsageType: g.Keys[1],
					CostUSD:   aws.ToString(cost.Amount),
					Quantity:  aws.ToString(quantity.Amount),
					Unit:      aws.ToString(quantity.Unit),
				})
			}
			hours = append(hours, h)
		}
		if out.NextPageToken == nil {
			return hours, requests, nil
		}
		input.NextPageToken = out.NextPageToken
	}
}

// 「[Fable 5.2] A day is one object, named after its date, holding the hours of it AWS has」
// 「[Fable 5.2] filled in. An hour AWS has not filled in yet comes back with no groups and」
// 「[Fable 5.2] is left out; a later run writes the day again with it.」
func byDay(hours []hour) (filled map[string][]hour, empty int) {
	filled = map[string][]hour{}
	for _, h := range hours {
		if len(h.Rows) == 0 {
			empty++
			continue
		}
		key := h.Start.UTC().Format("2006/01/02") + ".json"
		filled[key] = append(filled[key], h)
	}
	return filled, empty
}

// 「[Fable 5.2] A day AWS has since revised is written over what was there.」
func put(ctx context.Context, to *s3.Client, bucket, key string, hours []hour) error {
	body, err := json.Marshal(hours)
	if err != nil {
		return fmt.Errorf("encode %s: %w", key, err)
	}
	if _, err := to.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(body),
		ContentType: aws.String("application/json"),
	}); err != nil {
		return fmt.Errorf("write s3://%s/%s: %w", bucket, key, err)
	}
	return nil
}
