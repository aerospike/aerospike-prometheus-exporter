package statprocessors

import (
	"strings"
	"testing"
	"time"

	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/commons"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The same restore job as the server printed it while it was running and after an operator aborted it.
// Both are real restore-status captures.
const (
	capRestoreActive = "job-id=261205T072316-9wv5:ns=test:kind=cold:state=ACTIVE:restore-rps=0:restore-worker-threads=8:" +
		"restore-download-threads=8:ns_state=PREPARING:start_time=2026-12-05 07.23.16.752 UTC:joiner=false:placeholder=false:" +
		"pids_in_scope=4096:progress_pct=0.00:missing_layout_nodes=0:n_done_nodes=0:ref_time=534151396:cluster_key=CB29085C78B3:" +
		"node_done=false:done=false:clear=required:clear_zeroed_bytes=0:clear_ms=0:total=0:applied=0:deletes=0:filtered=0:" +
		"filtered_not_ours=0:filter_exits=0:exit_shadowed=0:exit_cap_hit=false:failed=0:recs_per_sec=0:pending_q_depth=0:" +
		"pending_q_cap=0:last_lap_ms=90"

	capRestoreAborted = "job-id=261205T072316-9wv5:ns=test:kind=cold:state=ABORTED:restore-rps=0:restore-worker-threads=8:" +
		"restore-download-threads=8:ns_state=NONE:start_time=2026-12-05 07.23.16.752 UTC:finish_time=2026-12-05 11.02.13.619 UTC:" +
		"joiner=false:placeholder=false:pids_in_scope=4096:progress_pct=0.00:missing_layout_nodes=0:n_done_nodes=0:" +
		"ref_time=534151396:cluster_key=CB29085C78B3:node_done=false:done=false:clear=none:clear_zeroed_bytes=0:clear_ms=0:" +
		"total=0:applied=0:deletes=0:filtered=0:filtered_not_ours=0:filter_exits=0:exit_shadowed=0:exit_cap_hit=false:failed=0:" +
		"recs_per_sec=0:pending_q_depth=0:pending_q_cap=0:error_reason=aborted by operator:abort_origin=operator"
)

// capRestoreComplete is a restore that finished successfully, as the server printed it.
const capRestoreComplete = "job-id=261125T073858-k16l:ns=test:kind=cold:state=COMPLETE:restore-rps=0:restore-worker-threads=8:" +
	"restore-download-threads=8:ns_state=NONE:start_time=2026-11-25 07.38.58.774 UTC:" +
	"finish_time=2026-11-25 07.48.16.841 UTC:joiner=false:placeholder=false:pids_in_scope=4096:" +
	"progress_pct=100.00:missing_layout_nodes=0:n_done_nodes=1:source_consistency=strict:ref_time=533288338:" +
	"cluster_key=BF60EE7585F1:node_done=true:done=true:clear=none:clear_zeroed_bytes=134217728:clear_ms=6875:" +
	"total=9839:applied=8989:deletes=0:filtered=850:filtered_not_ours=0:filter_exits=0:exit_shadowed=0:" +
	"exit_cap_hit=false:failed=0:recs_per_sec=95:pending_q_depth=0:pending_q_cap=0"

// laterRestoreComplete is capRestoreComplete as a restore that finished a week later.
func laterRestoreComplete(jobID string, finish string) string {
	r := strings.Replace(capRestoreComplete, "261125T073858-k16l", jobID, 1)
	return strings.Replace(r, "2026-11-25 07.48.16.841 UTC", finish, 1)
}

func refreshRestore(t *testing.T, response string) map[string]AerospikeStat {
	t.Helper()

	bw := NewBackupRestoreStatsProcessor(backupState(t))
	metrics, err := bw.Refresh(nil, map[string]string{KEY_RESTORE_STATUS: response})
	require.NoError(t, err)

	byName := map[string]AerospikeStat{}
	for _, m := range metrics {
		if m.Context == commons.CTX_RESTORE {
			byName[m.Name] = m
		}
	}
	return byName
}

func TestCapturedRestoreActive(t *testing.T) {
	byName := refreshRestore(t, capRestoreActive)

	job, ok := byName[STAT_JOB]
	require.True(t, ok)
	assertLabel(t, job, commons.METRIC_LABEL_STATE, "ACTIVE")
	assertLabel(t, job, commons.METRIC_LABEL_KIND, "cold")
	assertLabel(t, job, commons.METRIC_LABEL_NS_STATE, "PREPARING")
	assertLabel(t, job, commons.METRIC_LABEL_CLUSTER_KEY, "CB29085C78B3")

	start, ok := byName["start_time"]
	require.True(t, ok)
	assert.Equal(t, float64(time.Date(2026, 12, 5, 7, 23, 16, int(752*time.Millisecond), time.UTC).UnixMilli()), start.Value)

	// a running restore has no finish_time at all, and clear is text with no label, so it is not exported
	_, ok = byName["finish_time"]
	assert.False(t, ok)
	_, ok = byName["clear"]
	assert.False(t, ok)

	lap, ok := byName["last_lap_ms"]
	require.True(t, ok)
	assert.Equal(t, 90.0, lap.Value)
	assert.Equal(t, commons.MetricTypeGauge, lap.MType)

	// settings keep their hyphens, counters are the tallies of a job
	threads, ok := byName["restore-worker-threads"]
	require.True(t, ok)
	assert.Equal(t, 8.0, threads.Value)
	applied, ok := byName["applied"]
	require.True(t, ok)
	assert.Equal(t, commons.MetricTypeCounter, applied.MType)
}

func TestCapturedRestoreAbortedIsNeverLimited(t *testing.T) {
	// even with every COMPLETE job turned off, an ABORTED restore is still reported
	bw := NewBackupRestoreStatsProcessor(backupState(t))
	keepJobs(intPtr(0))

	assert.Equal(t, []string{"261205T072316-9wv5"}, reportedJobsFrom(t, bw, commons.CTX_RESTORE, capRestoreAborted))
}

func TestCapturedRestoreAborted(t *testing.T) {
	byName := refreshRestore(t, capRestoreAborted)

	job, ok := byName[STAT_JOB]
	require.True(t, ok)
	assertLabel(t, job, commons.METRIC_LABEL_STATE, "ABORTED")
	assertLabel(t, job, commons.METRIC_LABEL_NS_STATE, "NONE")

	finish, ok := byName["finish_time"]
	require.True(t, ok)
	assert.Equal(t, float64(time.Date(2026, 12, 5, 11, 2, 13, int(619*time.Millisecond), time.UTC).UnixMilli()), finish.Value)

	// error_reason and abort_origin are not job labels for now, and they are text, so they are not metrics
	for _, label := range job.Labels {
		assert.NotEqual(t, commons.METRIC_LABEL_ERROR_REASON, label)
		assert.NotEqual(t, commons.METRIC_LABEL_ABORT_ORIGIN, label)
	}
	_, ok = byName["error_reason"]
	assert.False(t, ok)
	_, ok = byName["abort_origin"]
	assert.False(t, ok)
}

func TestCapturedRestoreCompleteLimited(t *testing.T) {
	newer := laterRestoreComplete("261202T100000-abcd", "2026-12-02 10.09.00.000 UTC")
	newest := laterRestoreComplete("261204T100000-wxyz", "2026-12-04 10.09.00.000 UTC")

	// list order as the server prints it: newest first, with the aborted job from 12-05 on top
	response := joinRecords(capRestoreAborted, newest, newer, capRestoreComplete)

	tests := []struct {
		name     string
		keep     *int
		expected []string
	}{
		{"unset keeps three", nil, []string{"261205T072316-9wv5", "261204T100000-wxyz", "261202T100000-abcd", "261125T073858-k16l"}},
		{"one", intPtr(1), []string{"261205T072316-9wv5", "261204T100000-wxyz"}},
		{"none", intPtr(0), []string{"261205T072316-9wv5"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bw := NewBackupRestoreStatsProcessor(backupState(t))
			keepJobs(tt.keep)

			assert.Equal(t, tt.expected, reportedJobsFrom(t, bw, commons.CTX_RESTORE, response))
		})
	}
}

// ref_time is the same for the whole job and differs between jobs, so it is a gauge, never a counter.
func TestCapturedRestoreRefTimeIsGauge(t *testing.T) {
	byName := refreshRestore(t, capRestoreComplete)

	refTime, ok := byName["ref_time"]
	require.True(t, ok)
	assert.Equal(t, commons.MetricTypeGauge, refTime.MType)
	assert.Equal(t, 533288338.0, refTime.Value)
}

// capRestoreComplete2 finished after the aborted job above, and the server listed it first.
const capRestoreComplete2 = "job-id=261205T110729-6q65:ns=test:kind=cold:state=COMPLETE:restore-rps=0:restore-worker-threads=8:" +
	"restore-download-threads=8:ns_state=NONE:start_time=2026-12-05 11.07.29.732 UTC:finish_time=2026-12-05 11.16.10.622 UTC:" +
	"joiner=false:placeholder=false:pids_in_scope=4096:progress_pct=100.00:missing_layout_nodes=0:n_done_nodes=1:" +
	"source_consistency=strict:ref_time=534164849:cluster_key=6F6046047042:node_done=true:done=true:clear=none:" +
	"clear_zeroed_bytes=67108864:clear_ms=8767:total=9839:applied=8989:deletes=0:filtered=850:filtered_not_ours=0:" +
	"filter_exits=0:exit_shadowed=0:exit_cap_hit=false:failed=0:recs_per_sec=11:pending_q_depth=0:pending_q_cap=0"

// TestCapturedRestoreStatusResponse uses a restore-status response as the server printed it: a COMPLETE job
// listed ahead of the ABORTED one because it finished later, which is also how the list is ranked.
func TestCapturedRestoreStatusResponse(t *testing.T) {
	response := joinRecords(capRestoreComplete2, capRestoreAborted)

	tests := []struct {
		name     string
		keep     *int
		expected []string
	}{
		{"unset", nil, []string{"261205T110729-6q65", "261205T072316-9wv5"}},
		{"none", intPtr(0), []string{"261205T072316-9wv5"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bw := NewBackupRestoreStatsProcessor(backupState(t))
			keepJobs(tt.keep)

			assert.Equal(t, tt.expected, reportedJobsFrom(t, bw, commons.CTX_RESTORE, response))
		})
	}
}
