package statprocessors

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/commons"
	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/config"

	log "github.com/sirupsen/logrus"
)

const (
	KEY_BACKUP_STATUS  = "backup-status"
	KEY_RESTORE_STATUS = "restore-status"

	// STAT_JOB is emitted as its own gauge so jobs can be counted per state:
	// aerospike_backup_job / aerospike_restore_job, labeled with job_id and state.
	// The job_id stays a label on every other metric.
	STAT_JOB = "job"

	// STAT_ACHIEVED_CONSISTENCY is a gauge whose value is the consistency level reached:
	// 0 while it is "-", 1 for fuzzy, 2 for strict. The level is also the label.
	// It is matched with fieldKey, and the metric keeps the server's spelling (achieved_consistency on 8.2.2).
	STAT_ACHIEVED_CONSISTENCY = "achieved-consistency"

	// STAT_SOURCE_CONSISTENCY is the achieved consistency of the source backups a restore job has read so far, reported in restore-status.
	// It is handled like achieved-consistency: a gauge valued by the level, labeled with the level.
	STAT_SOURCE_CONSISTENCY = "source-consistency"

	// STATE_COMPLETE is the state of a job that finished successfully. Only these jobs are limited to the
	// newest completed_jobs_to_keep per namespace, and per restore kind, see selectJobsToReport.
	STATE_COMPLETE = "COMPLETE"

	// BACKUP_RESTORE_MIN_BUILD is the first server build that reports backup-status and restore-status.
	// Keep this at 8.2.1. For local testing against an 8.1.1 server, change it locally only and do
	// not commit that change.
	BACKUP_RESTORE_MIN_BUILD = "8.2.1"
)

// BackupRestoreStatsProcessor exports the per-node status of in-server backup and restore jobs.
// Both info commands are enterprise-only and gated behind --preview backup-restore, so on any
// other node the response is an error and nothing is emitted.
type BackupRestoreStatsProcessor struct {
	backupMetrics  map[string]AerospikeStat
	restoreMetrics map[string]AerospikeStat
	sharedState    *StatProcessorSharedState
}

func NewBackupRestoreStatsProcessor(state *StatProcessorSharedState) *BackupRestoreStatsProcessor {
	return &BackupRestoreStatsProcessor{
		sharedState:    state,
		backupMetrics:  make(map[string]AerospikeStat),
		restoreMetrics: make(map[string]AerospikeStat),
	}
}

func (bw *BackupRestoreStatsProcessor) PassOneKeys() []string {
	log.Tracef("backup-restore-passonekeys:nil")

	return nil
}

func (bw *BackupRestoreStatsProcessor) PassTwoKeys(passOneStats map[string]string) []string {
	if bw.sharedState.CheckpointSaveInProgress {
		log.Tracef("backup-restore-passtwokeys:nil")
		return nil
	}

	// in-server backup and restore is only available from BACKUP_RESTORE_MIN_BUILD onwards
	ge, err := isBuildVersionGreaterThanOrEqual(bw.sharedState.Build, BACKUP_RESTORE_MIN_BUILD)

	if err != nil {
		return nil
	}

	if !ge {
		log.Tracef("backup-restore-passtwokeys:nil")
		return nil
	}

	log.Tracef("backup-restore-passtwokeys:%s", []string{KEY_BACKUP_STATUS, KEY_RESTORE_STATUS})

	return []string{KEY_BACKUP_STATUS, KEY_RESTORE_STATUS}
}

func (bw *BackupRestoreStatsProcessor) Refresh(infoKeys []string, rawMetrics map[string]string) ([]AerospikeStat, error) {

	var allMetricsToSend = []AerospikeStat{}

	allMetricsToSend = append(allMetricsToSend,
		bw.refreshJobs(commons.CTX_BACKUP, bw.backupMetrics, rawMetrics[KEY_BACKUP_STATUS])...)

	allMetricsToSend = append(allMetricsToSend,
		bw.refreshJobs(commons.CTX_RESTORE, bw.restoreMetrics, rawMetrics[KEY_RESTORE_STATUS])...)

	return allMetricsToSend, nil
}

// refreshJobs parses one status response. Each record is one job, records are ';' separated and
// fields within a record are ':' separated, e.g. job-id=<jid>:ns=<name>:state=<STATE>:progress-pct=<f>
func (bw *BackupRestoreStatsProcessor) refreshJobs(context commons.ContextType, metrics map[string]AerospikeStat, response string) []AerospikeStat {

	var allMetricsToSend = []AerospikeStat{}

	if !isValidStatusResponse(response) {
		return allMetricsToSend
	}

	log.Tracef("%s-stats:%v", context, response)

	// every record is parsed before any is emitted: whether a COMPLETE job is reported depends on the
	// other COMPLETE jobs in the same response
	jobRecords := strings.Split(response, ";")
	records := make([]jobRecord, 0, len(jobRecords))

	for i := range jobRecords {
		stats := commons.ParseStats(jobRecords[i], ":")

		// fields looked up by their hyphenated name, whichever spelling the server used
		fields := make(map[string]string, len(stats))
		for stat, value := range stats {
			fields[fieldKey(stat)] = value
		}

		// records without a job-id are not jobs, e.g. restore-status "ns=<name>:ns-state=<STATE>"
		jobID, hasJobID := fields["job-id"]
		if !hasJobID {
			continue
		}

		records = append(records, jobRecord{stats: stats, fields: fields, jobID: jobID})
	}

	report := selectJobsToReport(context, records, config.Cfg.CompletedJobsToKeep())

	for i := range records {
		if !report[i] {
			continue
		}

		stats, fields, jobID := records[i].stats, records[i].fields, records[i].jobID

		labels := []string{commons.METRIC_LABEL_CLUSTER_NAME, commons.METRIC_LABEL_SERVICE, commons.METRIC_LABEL_NS, commons.METRIC_LABEL_JOB_ID}
		labelValues := []string{bw.sharedState.ClusterName, bw.sharedState.Service, fields["ns"], jobID}

		// the job is also emitted as its own gauge so the number of jobs in each state can be counted:
		// aerospike_backup_job{job_id="b1",state="BASE_SCAN_ACTIVE"} 1
		// the remaining labels are conditional, so each is added only when the server emitted it
		if state, hasState := fields["state"]; hasState {
			jobLabels := append(labels, commons.METRIC_LABEL_STATE)
			jobLabelValues := append(labelValues, state)

			// restore rows name their lane, the namespace's restore gate, and — when restoring a
			// list of backups or a frozen layout — which backup and which cluster key
			jobLabels, jobLabelValues = appendLabelIfPresent(jobLabels, jobLabelValues, commons.METRIC_LABEL_KIND, fields["kind"])
			jobLabels, jobLabelValues = appendLabelIfPresent(jobLabels, jobLabelValues, commons.METRIC_LABEL_NS_STATE, fields["ns-state"])
			jobLabels, jobLabelValues = appendLabelIfPresent(jobLabels, jobLabelValues, commons.METRIC_LABEL_BACKUP_ID, fields["backup-id"])
			jobLabels, jobLabelValues = appendLabelIfPresent(jobLabels, jobLabelValues, commons.METRIC_LABEL_CLUSTER_KEY, fields["cluster-key"])

			allMetricsToSend = append(allMetricsToSend, bw.jobMetric(context, metrics, jobLabels, jobLabelValues))
		}

		for stat, value := range stats {
			key := fieldKey(stat)

			// achieved-consistency and source-consistency are enums ("-", "fuzzy", "strict"), so each is
			// its own gauge valued by the level and labeled with it, rather than a number
			if key == STAT_ACHIEVED_CONSISTENCY {
				allMetricsToSend = append(allMetricsToSend,
					bw.consistencyMetric(context, metrics, stat, value, commons.METRIC_LABEL_ACHIEVED_CONSISTENCY, labels, labelValues))
				continue
			}
			if key == STAT_SOURCE_CONSISTENCY {
				allMetricsToSend = append(allMetricsToSend,
					bw.consistencyMetric(context, metrics, stat, value, commons.METRIC_LABEL_SOURCE_CONSISTENCY, labels, labelValues))
				continue
			}

			// identifiers and non-numeric descriptors are used as labels, not as metrics.
			// cluster-key is hex, so an all-digit key would otherwise slip through as a number.
			if key == "job-id" || key == "ns" || key == "cluster-key" || key == "backup-id" {
				continue
			}

			pv, ok := numericValue(key, value)
			if !ok {
				continue
			}

			// a stat name the exporters cannot use is skipped, not exported: the OTel executor stops the whole
			// exporter when it cannot create an instrument, and Prometheus would reject the series
			if !isUsableStatName(stat) {
				log.Debugf("%s: skipping stat %q, its name cannot be used as a metric name", context, stat)
				continue
			}

			asMetric, exists := metrics[stat]

			if !exists {
				allowed := isMetricAllowed(context, stat)
				asMetric = NewAerospikeStat(context, stat, allowed)
				// the type comes from gauge_stats_list.toml (backup_gauge_stats / restore_gauge_stats),
				// the same as the other contexts: listed is a gauge, unlisted is a counter
				asMetric.MType = backupRestoreMetricType(context, stat)
				metrics[stat] = asMetric
			}

			asMetric.updateValues(pv, labels, labelValues)
			allMetricsToSend = append(allMetricsToSend, asMetric)
		}
	}

	return allMetricsToSend
}

// jobRecord is one parsed job from a backup-status or restore-status response.
type jobRecord struct {
	stats  map[string]string // fields as the server printed them
	fields map[string]string // the same fields with underscores read as hyphens
	jobID  string
}

// selectJobsToReport returns, for each record, whether its job is reported.
//
// The server keeps a rolling list of its last 100 jobs, so a response mostly holds old COMPLETE jobs whose
// values never change. Jobs in any other state (running, FAILED, ABORTED, or one this exporter does not know)
// are always reported. COMPLETE jobs are grouped per namespace, and per restore kind, and only the newest
// `keep` of each group are reported. The newest is the one with the latest finish-time. A job with no
// finish-time yet is the newest: the server can print COMPLETE a moment before it writes finish-time. So is
// one whose finish-time cannot be read, which makes the order fall back to the server's own, newest first.
// Equal finish-times keep the server's order for the same reason.
//
// Nothing is remembered between refreshes, so the result is the same after an exporter restart.
func selectJobsToReport(context commons.ContextType, records []jobRecord, keep int) []bool {
	report := make([]bool, len(records))
	completed := make(map[string][]int)

	for i := range records {
		if !strings.EqualFold(strings.TrimSpace(records[i].fields["state"]), STATE_COMPLETE) {
			report[i] = true
			continue
		}

		group := records[i].fields["ns"] + "\x00" + valueOrEmpty(records[i].fields["kind"])
		completed[group] = append(completed[group], i)
	}

	dropped := 0

	for _, indexes := range completed {
		// indexes are in response order, so a stable sort keeps that order between equal finish-times
		sort.SliceStable(indexes, func(a, b int) bool {
			return finishedAt(context, records[indexes[a]]) > finishedAt(context, records[indexes[b]])
		})

		kept := keep
		if kept > len(indexes) {
			kept = len(indexes)
		}

		for _, i := range indexes[:kept] {
			report[i] = true
		}

		dropped += len(indexes) - kept
	}

	if dropped > 0 {
		log.Tracef("%s-stats: %d older COMPLETE jobs not reported, newest %d per namespace, and per restore kind, kept", context, dropped, keep)
	}

	return report
}

// finishedAt is the job's finish-time in unix milliseconds. A job with no finish-time, "-", or one that
// cannot be read sorts as the newest.
func finishedAt(context commons.ContextType, record jobRecord) int64 {
	value := record.fields["finish-time"]

	if value == "" || value == "-" {
		return math.MaxInt64
	}

	t, ok := parseServerTime(value)
	if !ok {
		log.Debugf("%s: unparseable finish-time %q on job %s", context, value, record.jobID)
		return math.MaxInt64
	}

	return t.UnixMilli()
}

// valueOrEmpty reads a field the way appendLabelIfPresent does: "-" means the server had nothing to say.
func valueOrEmpty(value string) string {
	if value == "-" {
		return ""
	}

	return value
}

// backupRestoreMetricType reads the stat's type from gauge_stats_list.toml. The name is matched with
// underscores read as hyphens, so both spellings resolve to the same entry.
func backupRestoreMetricType(context commons.ContextType, stat string) commons.MetricType {
	if isGauge(context, fieldKey(stat)) {
		return commons.MetricTypeGauge
	}

	return commons.MetricTypeCounter
}

// isUsableStatName reports whether a server stat name can become a metric name in both Prometheus and
// OpenTelemetry. The names of the stats known today are letters, digits, underscores and hyphens, and anything
// else (brackets, spaces, colons, non-ASCII letters) means a field this exporter does not understand.
func isUsableStatName(stat string) bool {
	if stat == "" {
		return false
	}

	for _, r := range stat {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}

	return true
}

// fieldKey is a field's name with underscores read as hyphens. Earlier builds print every field with
// hyphens (start-time); 8.2.2 prints stats with underscores (start_time, progress_pct) and keeps hyphens
// on identifiers and settings (job-id, backup-rps). Metrics keep the server's own spelling.
func fieldKey(stat string) string {
	return strings.ReplaceAll(stat, "_", "-")
}

// isValidStatusResponse reports whether a status response holds job records rather than a command
// error such as "ERROR:4:unrecognized command". Only the start of the response is checked: a job's
// error-reason can itself contain "error:", and isValidResponse would then drop every job on the node.
func isValidStatusResponse(response string) bool {
	trimmed := strings.TrimSpace(response)

	return trimmed != "" && !strings.HasPrefix(strings.ToLower(trimmed), "error")
}

// jobMetric emits one gauge per job, valued 1, labeled with job_id and the job's state.
// It is always a gauge: "job" has no hyphen and is not in gauge_stats_list.toml, so it would
// otherwise be typed as a counter.
func (bw *BackupRestoreStatsProcessor) jobMetric(context commons.ContextType, metrics map[string]AerospikeStat, labels []string, labelValues []string) AerospikeStat {

	asMetric, exists := metrics[STAT_JOB]

	if !exists {
		allowed := isMetricAllowed(context, STAT_JOB)
		asMetric = NewAerospikeStat(context, STAT_JOB, allowed)
		asMetric.MType = commons.MetricTypeGauge
		metrics[STAT_JOB] = asMetric
	}

	asMetric.updateValues(1, labels, labelValues)

	return asMetric
}

// consistencyLevel maps a consistency enum (achieved-consistency or source-consistency) to a number:
// 0 for "-" (nothing yet), 1 for fuzzy, 2 for strict. The server contract lists -, fuzzy and strict.
// relaxed is the name earlier builds used for fuzzy, so it maps to the same level.
func consistencyLevel(value string) float64 {
	switch strings.ToLower(value) {
	case "fuzzy", "relaxed":
		return 1
	case "strict":
		return 2
	default:
		return 0
	}
}

// consistencyMetric emits one gauge per job for a consistency enum (achieved or source consistency).
// The level is both the value and the label, so it can be read as a number or filtered by name.
func (bw *BackupRestoreStatsProcessor) consistencyMetric(context commons.ContextType, metrics map[string]AerospikeStat, stat string, consistency string, label string, labels []string, labelValues []string) AerospikeStat {

	asMetric, exists := metrics[stat]

	if !exists {
		allowed := isMetricAllowed(context, stat)
		asMetric = NewAerospikeStat(context, stat, allowed)
		asMetric.MType = commons.MetricTypeGauge
		metrics[stat] = asMetric
	}

	asMetric.updateValues(consistencyLevel(consistency),
		append(labels, label), append(labelValues, consistency))

	return asMetric
}

// appendLabelIfPresent adds a label only when the server emitted a real value for it.
// An absent field, an empty value, or "-" all mean the field was not emitted.
func appendLabelIfPresent(labels []string, labelValues []string, label string, value string) ([]string, []string) {
	if value == "" || value == "-" {
		return labels, labelValues
	}

	return append(labels, label), append(labelValues, value)
}

// serverTimeFormats are the UTC timestamps the status commands emit. The live server prints
// "2026-11-10 06.55.05.903 UTC"; the spec example is the compact "20260728T161500.250Z".
var serverTimeFormats = []string{
	"2006-01-02 15.04.05.000 MST",
	"20060102T150405.000Z",
}

// numericValue returns the metric value for one field; booleans become 1 or 0.
// Timestamps become unix milliseconds so a job's duration is finish-time minus start-time.
// finish-time is "-" (or unparseable) while the job has not finished, and is exported as 0 so
// the metric is always present. start-time is skipped instead: a 0 there is a real epoch and
// would make the duration enormous.
func numericValue(stat string, value string) (float64, bool) {
	if stat == "start-time" || stat == "finish-time" {
		if value == "-" {
			return 0, stat == "finish-time"
		}

		t, ok := parseServerTime(value)
		if !ok {
			log.Debugf("backup-restore: unparseable %s %q", stat, value)
			return 0, stat == "finish-time"
		}

		return float64(t.UnixMilli()), true
	}

	pv, err := commons.TryConvert(value)
	if err != nil {
		return 0, false
	}

	// "inf" and "nan" parse as numbers, but they are text a stat could carry, not measurements
	if math.IsNaN(pv) || math.IsInf(pv, 0) {
		return 0, false
	}

	return pv, true
}

func parseServerTime(value string) (time.Time, bool) {
	for _, format := range serverTimeFormats {
		if t, err := time.Parse(format, value); err == nil {
			return t, true
		}
	}

	return time.Time{}, false
}
