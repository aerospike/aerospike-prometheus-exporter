package statprocessors

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/commons"
	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The records below follow what an 8.2.x server printed for backup-status: stats use underscores, identifiers
// and settings use hyphens, the list is newest first, and a running job has no finish_time at all.
const (
	capRunning = "job-id=261205T062601-wp3i:ns=test:state=BASE_SCAN_ACTIVE:backup-rps=0:backup-policy=strict:recs_backed_up=511:" +
		"progress_pct=14.56:change_stream_active=false:start_time=2026-12-05 06.26.02.037 UTC:last_lap_ms=174"

	capComplete1 = "job-id=261205T061353-wyyf:ns=test:state=COMPLETE:backup-rps=0:backup-policy=strict:achieved_consistency=strict:" +
		"recs_backed_up=511:progress_pct=100.00:start_time=2026-12-05 06.13.53.672 UTC:finish_time=2026-12-05 06.22.03.207 UTC"
	capComplete2 = "job-id=261204T045242-2kg8:ns=test:state=COMPLETE:backup-rps=0:backup-policy=strict:achieved_consistency=strict:" +
		"recs_backed_up=511:progress_pct=100.00:start_time=2026-12-04 04.52.42.077 UTC:finish_time=2026-12-04 05.01.05.426 UTC"
	capComplete3 = "job-id=261204T044601-i7ob:ns=test:state=COMPLETE:backup-rps=0:backup-policy=strict:achieved_consistency=strict:" +
		"recs_backed_up=511:progress_pct=100.00:start_time=2026-12-04 04.46.01.785 UTC:finish_time=2026-12-04 04.54.28.808 UTC"
	capComplete4 = "job-id=261204T043914-vnmo:ns=test:state=COMPLETE:backup-rps=0:backup-policy=strict:achieved_consistency=strict:" +
		"recs_backed_up=511:progress_pct=100.00:start_time=2026-12-04 04.39.14.560 UTC:finish_time=2026-12-04 04.47.51.027 UTC"

	capFailed = "job-id=261204T033017-zdue:ns=test:state=FAILED:backup-rps=0:backup-policy=strict:achieved_consistency=strict:" +
		"recs_backed_up=511:progress_pct=95.00:start_time=2026-12-04 03.30.17.895 UTC:finish_time=2026-12-04 04.34.02.132 UTC:" +
		"error_reason=final flush failed - manifests or metadata.json not durable"
	capAborted = "job-id=261204T033703-t1bq:ns=test:state=ABORTED:backup-rps=0:backup-policy=strict:recs_backed_up=511:" +
		"progress_pct=63.55:start_time=2026-12-04 03.37.03.182 UTC:finish_time=2026-12-04 04.34.01.954 UTC:" +
		"error_reason=object store upload failed (segment or manifest not written):abort_origin=server"

	capComplete5 = "job-id=261204T032328-x2pb:ns=test:state=COMPLETE:backup-rps=0:backup-policy=strict:achieved_consistency=strict:" +
		"recs_backed_up=511:progress_pct=100.00:start_time=2026-12-04 03.23.28.801 UTC:finish_time=2026-12-04 03.32.12.531 UTC"
	capComplete6 = "job-id=261204T031637-2ji1:ns=test:state=COMPLETE:backup-rps=0:backup-policy=strict:achieved_consistency=strict:" +
		"recs_backed_up=511:progress_pct=100.00:start_time=2026-12-04 03.16.37.623 UTC:finish_time=2026-12-04 03.25.22.329 UTC"
)

// keepJobs sets completed_jobs_to_keep for one test. nil is the unset value, which means the default of 3.
func keepJobs(keep *int) {
	config.Cfg.Aerospike.CompletedJobsToKeep = keep
}

func intPtr(v int) *int {
	return &v
}

func joinRecords(records ...string) string {
	return strings.Join(records, ";")
}

// reportedJobs refreshes one backup-status response and returns the job-ids that were emitted, in the order
// of the response.
func reportedJobs(t *testing.T, context commons.ContextType, response string) []string {
	t.Helper()

	bw := NewBackupRestoreStatsProcessor(backupState(t))
	return reportedJobsFrom(t, bw, context, response)
}

func reportedJobsFrom(t *testing.T, bw *BackupRestoreStatsProcessor, context commons.ContextType, response string) []string {
	t.Helper()

	key := KEY_BACKUP_STATUS
	if context == commons.CTX_RESTORE {
		key = KEY_RESTORE_STATUS
	}

	metrics, err := bw.Refresh(nil, map[string]string{key: response})
	require.NoError(t, err)

	var ids []string
	for _, m := range metrics {
		if m.Context == context && m.Name == STAT_JOB {
			ids = append(ids, m.LabelValues[3])
		}
	}

	return ids
}

func TestCompletedJobsDefaultKeepsNewestThree(t *testing.T) {
	// completed_jobs_to_keep is not set, so the default of 3 applies
	ids := reportedJobs(t, commons.CTX_BACKUP, joinRecords(
		capRunning, capComplete1, capComplete2, capComplete3, capComplete4, capFailed, capAborted, capComplete5, capComplete6))

	// the running, FAILED and ABORTED jobs are never limited; of the six COMPLETE jobs only the newest three remain
	assert.Equal(t, []string{
		"261205T062601-wp3i",
		"261205T061353-wyyf",
		"261204T045242-2kg8",
		"261204T044601-i7ob",
		"261204T033017-zdue",
		"261204T033703-t1bq",
	}, ids)
}

func TestCompletedJobsKeepIsConfigurable(t *testing.T) {
	response := joinRecords(capRunning, capComplete1, capComplete2, capComplete3, capComplete4, capFailed, capAborted, capComplete5, capComplete6)

	tests := []struct {
		name     string
		keep     *int
		expected []string
	}{
		{"one", intPtr(1), []string{"261205T062601-wp3i", "261205T061353-wyyf", "261204T033017-zdue", "261204T033703-t1bq"}},
		{"none", intPtr(0), []string{"261205T062601-wp3i", "261204T033017-zdue", "261204T033703-t1bq"}},
		{"all of them", intPtr(100), []string{
			"261205T062601-wp3i", "261205T061353-wyyf", "261204T045242-2kg8", "261204T044601-i7ob", "261204T043914-vnmo",
			"261204T033017-zdue", "261204T033703-t1bq", "261204T032328-x2pb", "261204T031637-2ji1"}},
		{"unset", nil, []string{
			"261205T062601-wp3i", "261205T061353-wyyf", "261204T045242-2kg8", "261204T044601-i7ob", "261204T033017-zdue", "261204T033703-t1bq"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bw := NewBackupRestoreStatsProcessor(backupState(t))
			keepJobs(tt.keep)

			assert.Equal(t, tt.expected, reportedJobsFrom(t, bw, commons.CTX_BACKUP, response))
		})
	}
}

// TestCompletedJobsDroppedJobHasNoSeries checks that a job that is not reported emits nothing, not even its
// stats, and that the reported one keeps all of them.
func TestCompletedJobsDroppedJobHasNoSeries(t *testing.T) {
	bw := NewBackupRestoreStatsProcessor(backupState(t))
	keepJobs(intPtr(1))

	metrics, err := bw.Refresh(nil, map[string]string{KEY_BACKUP_STATUS: joinRecords(capComplete1, capComplete2)})
	require.NoError(t, err)

	perJob := map[string]int{}
	for _, m := range metrics {
		perJob[m.LabelValues[3]]++
	}

	assert.Greater(t, perJob["261205T061353-wyyf"], 0)
	assert.NotContains(t, perJob, "261204T045242-2kg8")
}

// TestCompletedJobsOrderedByFinishTimeNotByPosition checks that the newest is chosen by finish-time. The list
// below is oldest first, the reverse of what the server prints.
func TestCompletedJobsOrderedByFinishTimeNotByPosition(t *testing.T) {
	bw := NewBackupRestoreStatsProcessor(backupState(t))
	keepJobs(intPtr(2))

	ids := reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(capComplete6, capComplete5, capComplete4, capComplete3, capComplete2, capComplete1))

	assert.Equal(t, []string{"261204T045242-2kg8", "261205T061353-wyyf"}, ids)
}

// TestCompletedJobsRankedByFinishTimeAcrossOverlappingJobs checks that jobs which overlap are ranked by when
// they finished, not when they started. A real server listed a FAILED job that started earlier but finished
// later ahead of an ABORTED job that started later, so its list follows finish-time as well.
func TestCompletedJobsRankedByFinishTimeAcrossOverlappingJobs(t *testing.T) {
	// A started first but finished last, so it is the newest
	overlapA := "job-id=a:ns=test:state=COMPLETE:start_time=2026-12-04 01.00.00.000 UTC:finish_time=2026-12-04 03.00.00.000 UTC"
	overlapB := "job-id=b:ns=test:state=COMPLETE:start_time=2026-12-04 02.00.00.000 UTC:finish_time=2026-12-04 02.30.00.000 UTC"

	bw := NewBackupRestoreStatsProcessor(backupState(t))
	keepJobs(intPtr(1))

	assert.Equal(t, []string{"a"}, reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(overlapB, overlapA)))
}

// TestCompletedJobsWithoutFinishTimeIsNewest covers the moment the server prints COMPLETE before it has
// written finish_time, as it did for job 261203T190214-yi16.
func TestCompletedJobsWithoutFinishTimeIsNewest(t *testing.T) {
	justFinished := "job-id=261203T190214-yi16:ns=test:state=COMPLETE:achieved_consistency=strict:recs_backed_up=511:" +
		"progress_pct=100.00:start_time=2026-12-03 19.02.14.257 UTC:last_lap_ms=121919"

	tests := []struct {
		name     string
		response string
	}{
		{"first, as the server prints it", joinRecords(justFinished, capComplete1, capComplete2)},
		{"in the middle", joinRecords(capComplete1, justFinished, capComplete2)},
		{"last", joinRecords(capComplete1, capComplete2, justFinished)},
		{"finish_time is a dash", joinRecords(capComplete1, strings.Replace(justFinished, "last_lap_ms=121919", "finish_time=-", 1), capComplete2)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bw := NewBackupRestoreStatsProcessor(backupState(t))
			keepJobs(intPtr(1))

			assert.Equal(t, []string{"261203T190214-yi16"}, reportedJobsFrom(t, bw, commons.CTX_BACKUP, tt.response))
		})
	}
}

// TestCompletedJobsUnreadableFinishTimeFallsBackToServerOrder covers a server that prints finish-time in a
// format this exporter does not know: no job can be ranked, so the server's own order, newest first, decides.
func TestCompletedJobsUnreadableFinishTimeFallsBackToServerOrder(t *testing.T) {
	unreadable := func(id string) string {
		return "job-id=" + id + ":ns=test:state=COMPLETE:finish_time=not-a-time"
	}

	bw := NewBackupRestoreStatsProcessor(backupState(t))
	keepJobs(intPtr(2))

	ids := reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(unreadable("j3"), unreadable("j2"), unreadable("j1"), unreadable("j0")))

	assert.Equal(t, []string{"j3", "j2"}, ids)
}

func TestCompletedJobsLimitedPerNamespace(t *testing.T) {
	record := func(id, ns, finish string) string {
		return "job-id=" + id + ":ns=" + ns + ":state=COMPLETE:finish_time=2026-12-04 " + finish + " UTC"
	}

	bw := NewBackupRestoreStatsProcessor(backupState(t))
	keepJobs(intPtr(2))

	ids := reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(
		record("a4", "alpha", "04.00.00.000"), record("b4", "beta", "04.30.00.000"),
		record("a3", "alpha", "03.00.00.000"), record("b3", "beta", "03.30.00.000"),
		record("a2", "alpha", "02.00.00.000"), record("b2", "beta", "02.30.00.000"),
		record("a1", "alpha", "01.00.00.000"), record("b1", "beta", "01.30.00.000")))

	assert.Equal(t, []string{"a4", "b4", "a3", "b3"}, ids)
}

// TestCompletedJobsRestoreLimitedPerKind checks that cold and fuzzy restores are ranked on their own.
func TestCompletedJobsRestoreLimitedPerKind(t *testing.T) {
	record := func(id, kind, finish string) string {
		return "job-id=" + id + ":ns=test:kind=" + kind + ":state=COMPLETE:finish_time=2026-12-04 " + finish + " UTC"
	}

	bw := NewBackupRestoreStatsProcessor(backupState(t))
	keepJobs(intPtr(1))

	ids := reportedJobsFrom(t, bw, commons.CTX_RESTORE, joinRecords(
		record("cold2", "cold", "05.00.00.000"), record("fuzzy2", "fuzzy", "04.00.00.000"),
		record("cold1", "cold", "03.00.00.000"), record("fuzzy1", "fuzzy", "02.00.00.000")))

	assert.Equal(t, []string{"cold2", "fuzzy2"}, ids)
}

// TestCompletedJobsOtherStatesNeverLimited checks that only COMPLETE is limited, even when none are kept.
func TestCompletedJobsOtherStatesNeverLimited(t *testing.T) {
	states := []string{"RUNNING", "ACTIVE", "BASE_SCAN_ACTIVE", "FAILED", "ABORTED", "SOMETHING_NEW"}

	var records []string
	var expected []string
	for i, state := range states {
		id := "j" + string(rune('0'+i))
		records = append(records, "job-id="+id+":ns=test:state="+state+":finish_time=2026-12-04 01.00.00.000 UTC")
		expected = append(expected, id)
	}

	bw := NewBackupRestoreStatsProcessor(backupState(t))
	keepJobs(intPtr(0))

	assert.Equal(t, expected, reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(records...)))
}

func TestCompletedJobsStateMatchedIgnoringCase(t *testing.T) {
	bw := NewBackupRestoreStatsProcessor(backupState(t))
	keepJobs(intPtr(1))

	ids := reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(
		"job-id=new:ns=test:state=complete:finish_time=2026-12-04 02.00.00.000 UTC",
		"job-id=old:ns=test:state=COMPLETE:finish_time=2026-12-04 01.00.00.000 UTC"))

	assert.Equal(t, []string{"new"}, ids)
}

// TestCompletedJobsFollowsTheServerList checks that nothing is remembered: when a new job completes and the
// oldest reported one leaves the newest three, the next refresh no longer reports it, and a processor that
// starts fresh, as after a restart, reports the same jobs.
func TestCompletedJobsFollowsTheServerList(t *testing.T) {
	bw := NewBackupRestoreStatsProcessor(backupState(t))

	assert.Equal(t, []string{"261204T045242-2kg8", "261204T044601-i7ob", "261204T043914-vnmo"},
		reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(capComplete2, capComplete3, capComplete4, capComplete5)))

	afterNewJob := joinRecords(capComplete1, capComplete2, capComplete3, capComplete4, capComplete5)
	expected := []string{"261205T061353-wyyf", "261204T045242-2kg8", "261204T044601-i7ob"}

	assert.Equal(t, expected, reportedJobsFrom(t, bw, commons.CTX_BACKUP, afterNewJob))

	restarted := NewBackupRestoreStatsProcessor(backupState(t))
	assert.Equal(t, expected, reportedJobsFrom(t, restarted, commons.CTX_BACKUP, afterNewJob))
}

// TestCompletedJobsEveryReportedJobKeepsItsStats checks a reported COMPLETE job is emitted whole.
func TestCompletedJobsEveryReportedJobKeepsItsStats(t *testing.T) {
	bw := NewBackupRestoreStatsProcessor(backupState(t))
	keepJobs(intPtr(1))

	metrics, err := bw.Refresh(nil, map[string]string{KEY_BACKUP_STATUS: joinRecords(capComplete1, capComplete2)})
	require.NoError(t, err)

	names := map[string]bool{}
	for _, m := range metrics {
		names[m.Name] = true
	}

	for _, name := range []string{STAT_JOB, "achieved_consistency", "recs_backed_up", "progress_pct", "start_time", "finish_time", "backup-rps"} {
		assert.True(t, names[name], "reported job is missing %s", name)
	}
}

// TestCompletedJobsTopThreeAsJobsAccumulate follows one node over time. A job completes every day, so the
// server's list grows by one each refresh, newest first. The same processor refreshes every time, and it
// reports every job until there are more than three, then only the newest three.
func TestCompletedJobsTopThreeAsJobsAccumulate(t *testing.T) {
	// day n is a real COMPLETE record with the job-id suffixed -n and a finish_time of December n
	completeOn := func(n int) string {
		day := fmt.Sprintf("2026-12-%02d", n)
		r := strings.Replace(capComplete1, "261205T061353-wyyf", fmt.Sprintf("261205T061353-wyyf-%d", n), 1)
		return strings.Replace(r, "2026-12-05 06.22.03.207 UTC", day+" 06.22.03.207 UTC", 1)
	}

	bw := NewBackupRestoreStatsProcessor(backupState(t))

	var serverList []string // newest first, as the server prints it

	for n := 1; n <= 8; n++ {
		serverList = append([]string{completeOn(n)}, serverList...)

		var expected []string
		for newest := n; newest >= 1 && len(expected) < 3; newest-- {
			expected = append(expected, fmt.Sprintf("261205T061353-wyyf-%d", newest))
		}

		// two refreshes of the same response, like two scrapes: the answer does not change between them
		for scrape := 1; scrape <= 2; scrape++ {
			ids := reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(serverList...))
			assert.Equal(t, expected, ids, "after %d jobs, scrape %d", n, scrape)
		}
	}
}

// TestCompletedJobsTopThreeWithOnlyTheJobIDChanged is the same loop with the real record untouched except for
// the -n added to the job-id, so every job has the same finish_time. The ranking then falls back to the
// server's own order, newest first, and still keeps the first three.
func TestCompletedJobsTopThreeWithOnlyTheJobIDChanged(t *testing.T) {
	withSuffix := func(n int) string {
		return strings.Replace(capComplete1, "261205T061353-wyyf", fmt.Sprintf("261205T061353-wyyf-%d", n), 1)
	}

	bw := NewBackupRestoreStatsProcessor(backupState(t))

	var serverList []string

	for n := 1; n <= 6; n++ {
		serverList = append([]string{withSuffix(n)}, serverList...)

		var expected []string
		for newest := n; newest >= 1 && len(expected) < 3; newest-- {
			expected = append(expected, fmt.Sprintf("261205T061353-wyyf-%d", newest))
		}

		assert.Equal(t, expected, reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(serverList...)), "after %d jobs", n)
	}
}

// TestCompletedJobsTopThreeWithAnAbortedJobInTheList runs the daily loop again, and an operator aborts a job
// part way through. The real ABORTED record finished on 4 December between the COMPLETE jobs of the 3rd and the
// 4th, so the server lists it there. From the moment it exists it is always reported, and the COMPLETE jobs
// around it are still limited to the newest three.
func TestCompletedJobsTopThreeWithAnAbortedJobInTheList(t *testing.T) {
	const abortedID = "261204T033703-t1bq"

	completeOn := func(n int) (string, string) {
		id := fmt.Sprintf("261205T061353-wyyf-%d", n)
		r := strings.Replace(capComplete1, "261205T061353-wyyf", id, 1)
		return id, strings.Replace(r, "2026-12-05 06.22.03.207 UTC", fmt.Sprintf("2026-12-%02d 06.22.03.207 UTC", n), 1)
	}

	bw := NewBackupRestoreStatsProcessor(backupState(t))

	// what the server prints, newest first; ids lists the same jobs so the expectation does not read the records
	var serverList, ids []string

	// the events in the order they happen: COMPLETE jobs on days 1 to 3, the abort on day 4, then COMPLETE jobs
	// on days 4 to 8
	days := []int{1, 2, 3, 0, 4, 5, 6, 7, 8} // 0 is the abort

	for step, day := range days {
		id, record := abortedID, capAborted
		if day != 0 {
			id, record = completeOn(day)
		}

		// the abort finished after day 3 and before day 4, and everything else is newer than what came before
		serverList = append([]string{record}, serverList...)
		ids = append([]string{id}, ids...)

		// the newest three COMPLETE jobs, and the aborted job once it exists, in list order
		var expected []string
		completes := 0
		for _, listed := range ids {
			if listed == abortedID {
				expected = append(expected, listed)
				continue
			}
			if completes < 3 {
				expected = append(expected, listed)
				completes++
			}
		}

		assert.Equal(t, expected, reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(serverList...)), "step %d (day %d)", step+1, day)
	}

	// the final list holds 9 records: the aborted job and eight COMPLETE jobs, so four are reported
	assert.Equal(t, []string{"261205T061353-wyyf-8", "261205T061353-wyyf-7", "261205T061353-wyyf-6", abortedID},
		reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(serverList...)))
}
