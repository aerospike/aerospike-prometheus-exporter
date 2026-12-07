package executors

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/commons"
	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/config"
	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/statprocessors"
	"github.com/stretchr/testify/require"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// jobValues returns the value of every data point a metric reports in one collection, by job_id.
func jobValues(rm metricdata.ResourceMetrics, metricName string) map[string]float64 {
	values := map[string]float64{}

	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != metricName {
				continue
			}

			switch data := m.Data.(type) {
			case metricdata.Gauge[int64]:
				for _, dp := range data.DataPoints {
					v, _ := dp.Attributes.Value(commons.METRIC_LABEL_JOB_ID)
					values[v.AsString()] = float64(dp.Value)
				}
			case metricdata.Gauge[float64]:
				for _, dp := range data.DataPoints {
					v, _ := dp.Attributes.Value(commons.METRIC_LABEL_JOB_ID)
					values[v.AsString()] = dp.Value
				}
			case metricdata.Sum[int64]:
				for _, dp := range data.DataPoints {
					v, _ := dp.Attributes.Value(commons.METRIC_LABEL_JOB_ID)
					values[v.AsString()] = float64(dp.Value)
				}
			}
		}
	}

	return values
}

func jobIDs(values map[string]float64) []string {
	ids := []string{}
	for id := range values {
		ids = append(ids, id)
	}

	sort.Strings(ids)
	return ids
}

// TestOtelBackupRestoreTopKFollowsTheList runs the real backup and restore processor into the real OTel
// executor, as the ticker does. A COMPLETE job lands every refresh and an operator aborts one on the way. The
// exporter reports the newest three COMPLETE jobs and the aborted one, and every job that falls out of that set
// stops being exported, for every one of its stats, with unknown fields in the response all along.
//
// It runs for each way the exporter can send counters: cumulative, delta, and all_metrics_as_gauges. The job
// counters differ between them: a delta counter reports the whole value when a job first appears and 0 for a job
// that is still listed and has not changed, and the others report the cumulative value every time.
func TestOtelBackupRestoreTopKFollowsTheList(t *testing.T) {
	tests := []struct {
		name        string
		temporality string
		allAsGauges bool
		delta       bool
	}{
		{"cumulative counters", "cumulative", false, false},
		{"delta counters", commons.TEMPORALITY_DELTA, false, true},
		{"all metrics as gauges", commons.TEMPORALITY_DELTA, true, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runOtelTopK(t, tc.temporality, tc.allAsGauges, tc.delta)
		})
	}
}

func runOtelTopK(t *testing.T, temporality string, allAsGauges bool, delta bool) {
	useOtelNaming(t)
	config.Cfg.Agent.Otel.CounterTemporality = temporality
	config.Cfg.Agent.Otel.AllMetricsAsGauge = allAsGauges

	cwd, err := filepath.Abs(".")
	require.NoError(t, err)
	originalGauges := config.GaugeStatHandler
	t.Cleanup(func() { config.GaugeStatHandler = originalGauges })
	config.InitGaugeStats(filepath.Join(cwd, "..", "..", "..", "configs", "gauge_stats_list.toml"))

	oe := newConnectedExecutor()
	reader := sdkmetric.NewManualReader(sdkmetric.WithTemporalitySelector(oe.getTemporalitySelector))
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { require.NoError(t, provider.Shutdown(context.Background())) })
	meter := provider.Meter("ape-otel-topk-test")

	processor := statprocessors.NewBackupRestoreStatsProcessor(&statprocessors.StatProcessorSharedState{
		ClusterName: "c1", Service: "10.0.0.1:3000",
	})

	// COMPLETE restore job n: a real record with the job-id suffixed and the finish time moved to day n, plus
	// fields a newer server might print, including a name no metric system accepts
	restoreOn := func(n int) (string, string) {
		id := fmt.Sprintf("261125T073858-k16l-%d", n)
		return id, "job-id=" + id + ":ns=test:kind=cold:state=COMPLETE:restore-rps=0:restore-worker-threads=8:" +
			"restore-download-threads=8:ns_state=NONE:start_time=2026-11-25 07.38.58.774 UTC:" +
			fmt.Sprintf("finish_time=2026-12-%02d 07.48.16.841 UTC:", n) +
			"joiner=false:placeholder=false:pids_in_scope=4096:progress_pct=100.00:missing_layout_nodes=0:n_done_nodes=1:" +
			"source_consistency=strict:ref_time=533288338:cluster_key=BF60EE7585F1:node_done=true:done=true:clear=none:" +
			"clear_zeroed_bytes=134217728:clear_ms=6875:total=9839:applied=8989:deletes=0:filtered=850:filtered_not_ours=0:" +
			"filter_exits=0:exit_shadowed=0:exit_cap_hit=false:failed=0:recs_per_sec=95:pending_q_depth=0:pending_q_cap=0:" +
			"brand_new_counter=4:brand_new_text=hello:odd.name[0]=5"
	}

	// the aborted restore of 4 December, between the COMPLETE jobs of the 3rd and the 4th
	const abortedID = "261204T072316-9wv5"
	aborted := "job-id=" + abortedID + ":ns=test:kind=cold:state=ABORTED:restore-rps=0:ns_state=NONE:" +
		"start_time=2026-12-04 07.23.16.752 UTC:finish_time=2026-12-04 07.30.00.000 UTC:progress_pct=0.00:ref_time=534151396:" +
		"cluster_key=CB29085C78B3:done=false:applied=0:failed=0:error_reason=aborted by operator:abort_origin=operator"

	var serverList, listed []string // newest first

	for step, day := range []int{1, 2, 3, 0, 4, 5, 6, 7} { // 0 is the abort
		id, record := abortedID, aborted
		if day != 0 {
			id, record = restoreOn(day)
		}
		serverList = append([]string{record}, serverList...)
		listed = append([]string{id}, listed...)

		// the newest three COMPLETE jobs and the aborted job, once it exists
		var expected, expectedComplete []string
		completes := 0
		for _, jobID := range listed {
			switch {
			case jobID == abortedID:
				expected = append(expected, jobID)
			case completes < 3:
				expected = append(expected, jobID)
				expectedComplete = append(expectedComplete, jobID)
				completes++
			}
		}
		sort.Strings(expected)
		sort.Strings(expectedComplete)

		stats, err := processor.Refresh(nil, map[string]string{
			statprocessors.KEY_RESTORE_STATUS: strings.Join(serverList, ";"),
		})
		require.NoError(t, err)

		oe.processAndPushStats(meter, nil, stats, true)

		// one collection per step: a delta counter hands out its increase once
		rm := collectMetrics(t, reader)
		stat := func(name string) map[string]float64 { return jobValues(rm, "aerospike.server.restore."+name) }

		// every stat of a job reports the same jobs: the job gauge, a counter, a float gauge, a timestamp
		for _, name := range []string{"job", "applied", "progress_pct", "ref_time", "finish_time"} {
			require.Equal(t, expected, jobIDs(stat(name)), "step %d, stat %s", step+1, name)
		}

		// the stat the server added is exported for the COMPLETE jobs that print it, and the odd name never is
		require.Equal(t, expectedComplete, jobIDs(stat("brand_new_counter")), "step %d", step+1)
		require.Empty(t, stat("odd_name[0]"), "step %d", step+1)

		// the job counters. A job that is new in this step is the newest one, listed first.
		applied := stat("applied")
		for _, jobID := range expectedComplete {
			wantApplied := 8989.0
			if delta && jobID != listed[0] {
				wantApplied = 0 // still listed and unchanged, so a delta counter has nothing to add
			}
			require.Equal(t, wantApplied, applied[jobID], "step %d, applied of %s", step+1, jobID)
		}
		if _, ok := applied[abortedID]; ok {
			require.Equal(t, 0.0, applied[abortedID], "the aborted job applied nothing")
		}
	}

	// ref_time is a gauge, so it is a float and keeps its value
	require.Equal(t, 533288338.0, jobValues(collectMetrics(t, reader), "aerospike.server.restore.ref_time")[fmt.Sprintf("261125T073858-k16l-%d", 7)])
}
