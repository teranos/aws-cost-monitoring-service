// The lambda reads what AWS charged over the last two days, hour by hour, and
// writes each hour to an S3 bucket.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/costexplorer"
	cetypes "github.com/aws/aws-sdk-go-v2/service/costexplorer/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Each run reads the day before too, so an hour AWS had not filled in or has
// since revised is written again.
const window = 48 * time.Hour

type row struct {
	Service   string `json:"service"`
	UsageType string `json:"usage_type"`
	CostUSD   string `json:"cost_usd"`
	Quantity  string `json:"quantity"`
	Unit      string `json:"unit"`
}

type hour struct {
	Start     time.Time `json:"period_start"`
	End       time.Time `json:"period_end"`
	Estimated bool      `json:"estimated"`
	Rows      []row     `json:"rows"`
}

func main() {
	lambda.Start(handle)
}

func handle(ctx context.Context) error {
	bucket := os.Getenv("BUCKET")
	if bucket == "" {
		return fmt.Errorf("BUCKET must be set")
	}

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return fmt.Errorf("load AWS config: %w", err)
	}

	end := time.Now().UTC().Truncate(time.Hour)
	start := end.Add(-window)

	// Cost Explorer answers from us-east-1 only, whatever region the function runs in.
	ce := costexplorer.NewFromConfig(cfg, func(o *costexplorer.Options) { o.Region = "us-east-1" })
	hours, requests, err := costs(ctx, ce, start, end)
	if err != nil {
		return err
	}

	to := s3.NewFromConfig(cfg)
	written, empty := 0, 0
	for _, h := range hours {
		// An hour AWS has not filled in yet comes back with no groups. It is
		// not written, and the next run reads it again.
		if len(h.Rows) == 0 {
			empty++
			continue
		}
		key, err := put(ctx, to, bucket, h)
		if err != nil {
			return fmt.Errorf("hour %s: %w", h.Start.Format(time.RFC3339), err)
		}
		fmt.Printf("wrote %s: %s, %d rows, estimated=%t\n",
			key, h.Start.Format(time.RFC3339), len(h.Rows), h.Estimated)
		written++
	}
	fmt.Printf("%s..%s: %d hours written, %d empty, from %d Cost Explorer requests\n",
		start.Format(time.RFC3339), end.Format(time.RFC3339), written, empty, requests)
	return nil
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
			h := hour{Start: hStart, End: hEnd, Estimated: result.Estimated}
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

// An hour is one object, named after when it began, so an hour AWS has since
// revised is written over what was there.
func put(ctx context.Context, to *s3.Client, bucket string, h hour) (string, error) {
	body, err := json.Marshal(h)
	if err != nil {
		return "", fmt.Errorf("encode: %w", err)
	}
	key := h.Start.UTC().Format("2006/01/02/15") + ".json"
	if _, err := to.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(body),
		ContentType: aws.String("application/json"),
	}); err != nil {
		return "", fmt.Errorf("write s3://%s/%s: %w", bucket, key, err)
	}
	return key, nil
}
