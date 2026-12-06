package statprocessors

import (
	"testing"

	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/commons"
	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A newer server can add fields, states and values this exporter has never seen. None of them may stop the
// known fields of the same job, or the other jobs, from being exported.
func TestUnknownFieldsDoNotBreakKnownOnes(t *testing.T) {
	record := "job-id=u1:ns=test:kind=cold:state=SOMETHING_NEW:progress_pct=42.50:applied=7:" +
		"brand_new_counter=12:brand-new-setting=3:brand_new_flag=true:brand_new_text=hello world:" +
		"brand_new_empty=:brand_new_dash=-:odd.name[0]=5:with space=6:brand_new_Ü=7:no_equals_sign:=novalue:" +
		"brand_new_enum=strict:error_reason=disk error: no space left=really:restore-future-rps=100"

	for _, context := range []commons.ContextType{commons.CTX_BACKUP, commons.CTX_RESTORE} {
		t.Run(string(context), func(t *testing.T) {
			key := KEY_BACKUP_STATUS
			if context == commons.CTX_RESTORE {
				key = KEY_RESTORE_STATUS
			}

			bw := NewBackupRestoreStatsProcessor(backupState(t))

			var metrics []AerospikeStat
			require.NotPanics(t, func() {
				var err error
				metrics, err = bw.Refresh(nil, map[string]string{
					key: record + ";;" + "job-id=u2:ns=test:state=COMPLETE:progress_pct=100.00;",
				})
				require.NoError(t, err)
			})

			byJobAndName := map[string]AerospikeStat{}
			for _, m := range metrics {
				if m.Context == context {
					byJobAndName[m.LabelValues[3]+"/"+m.Name] = m
				}
			}

			// known fields of the odd job and of the next job are exported as usual
			progress, ok := byJobAndName["u1/progress_pct"]
			require.True(t, ok)
			assert.Equal(t, 42.5, progress.Value)
			_, ok = byJobAndName["u1/job"]
			assert.True(t, ok, "an unknown state is still reported")
			_, ok = byJobAndName["u2/progress_pct"]
			assert.True(t, ok, "the job after the odd one is not lost")

			// an unknown numeric or boolean field becomes a series of its own, so new stats show up without a release
			counter, ok := byJobAndName["u1/brand_new_counter"]
			require.True(t, ok)
			assert.Equal(t, 12.0, counter.Value)
			assert.Equal(t, commons.MetricTypeCounter, counter.MType, "unlisted stats are counters")
			flag, ok := byJobAndName["u1/brand_new_flag"]
			require.True(t, ok)
			assert.Equal(t, 1.0, flag.Value)

			// names that cannot be a metric name are skipped, whatever their value
			for _, name := range []string{"odd.name[0]", "with space", "brand_new_Ü"} {
				_, ok = byJobAndName["u1/"+name]
				assert.False(t, ok, name)
			}

			// text, empty and dash values, and fragments that are not key=value, are skipped
			for _, name := range []string{"brand_new_text", "brand_new_empty", "brand_new_dash", "brand_new_enum", "error_reason"} {
				_, ok = byJobAndName["u1/"+name]
				assert.False(t, ok, name)
			}
		})
	}
}

// "inf" and "nan" parse as floats, so a text field with such a value must not become a series.
func TestNumericValueRejectsNonFinite(t *testing.T) {
	for _, value := range []string{"inf", "+Inf", "-inf", "infinity", "nan", "NaN"} {
		_, ok := numericValue("some-field", value)
		assert.False(t, ok, value)
	}
}

// TestUnknownFieldsAddedToCapturedRecords takes real records and adds fields a newer server might print. Every
// series the real record gave is still there, with the same value, and only the numeric new field is added.
func TestUnknownFieldsAddedToCapturedRecords(t *testing.T) {
	tests := []struct {
		name     string
		context  commons.ContextType
		key      string
		original string
	}{
		{"backup", commons.CTX_BACKUP, KEY_BACKUP_STATUS, capComplete1},
		{"restore", commons.CTX_RESTORE, KEY_RESTORE_STATUS, capRestoreComplete2},
		{"aborted restore", commons.CTX_RESTORE, KEY_RESTORE_STATUS, capRestoreAborted},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := func(record string) map[string]float64 {
				bw := NewBackupRestoreStatsProcessor(backupState(t))
				metrics, err := bw.Refresh(nil, map[string]string{tt.key: record})
				require.NoError(t, err)

				out := map[string]float64{}
				for _, m := range metrics {
					out[m.Name] = m.Value
				}
				return out
			}

			before := values(tt.original)
			after := values(tt.original + ":brand_new_counter=12:brand_new_text=hello:brand_new_enum=strict:brand_new_empty=")

			for name, value := range before {
				assert.Equal(t, value, after[name], name)
			}

			assert.Len(t, after, len(before)+1)
			assert.Equal(t, 12.0, after["brand_new_counter"])
		})
	}
}

// TestUnknownFieldsFollowAllowlistAndBlocklist checks that the filters apply to a stat this exporter has never
// heard of, by the server's own spelling. A stat is exported when the allowlist is empty, so a new server stat
// shows up on its own, and when an allowlist is set it must match a pattern.
func TestUnknownFieldsFollowAllowlistAndBlocklist(t *testing.T) {
	record := "job-id=u1:ns=test:state=ACTIVE:applied=1:brand_new_counter=12:brand-new-setting=3"

	tests := []struct {
		name      string
		allowlist []string
		blocklist []string
		counter   bool
		setting   bool
	}{
		{"no lists", nil, nil, true, true},
		{"allowlist without the new stats", []string{"applied"}, nil, false, false},
		{"allowlist with a wildcard", []string{"brand_new_*"}, nil, true, false},
		{"allowlist names a stat", []string{"brand_new_counter", "brand-new-setting"}, nil, true, true},
		{"blocklist names a stat", nil, []string{"brand_new_counter"}, false, true},
		{"blocklist wins over allowlist", []string{"brand_new_*"}, []string{"brand_new_counter"}, false, false},
		{"blocklist of everything", nil, []string{"*"}, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bw := NewBackupRestoreStatsProcessor(backupState(t))
			config.Cfg.Aerospike.RestoreMetricsAllowlist = tt.allowlist
			config.Cfg.Aerospike.RestoreMetricsBlocklist = tt.blocklist

			metrics, err := bw.Refresh(nil, map[string]string{KEY_RESTORE_STATUS: record})
			require.NoError(t, err)

			allowed := map[string]bool{}
			for _, m := range metrics {
				allowed[m.Name] = m.IsAllowed
			}

			assert.Equal(t, tt.counter, allowed["brand_new_counter"])
			assert.Equal(t, tt.setting, allowed["brand-new-setting"])
		})
	}
}

// TestUnknownStateValuesDoNotBreak feeds states, kinds and consistency levels this exporter has never seen, and
// odd forms of the known ones. Nothing panics, every job is reported with its state as the label, and the
// COMPLETE limit does not apply to a state it does not know.
func TestUnknownStateValuesDoNotBreak(t *testing.T) {
	states := []string{"PAUSED", "SOMETHING_NEW", "", "-", "UNKNOWN", "ACTIVE, DRAINING", "état", "state with space", "FAILED_RETRYING"}

	for _, context := range []commons.ContextType{commons.CTX_BACKUP, commons.CTX_RESTORE} {
		t.Run(string(context), func(t *testing.T) {
			key := KEY_BACKUP_STATUS
			if context == commons.CTX_RESTORE {
				key = KEY_RESTORE_STATUS
			}

			var records, expected []string
			for i, state := range states {
				id := "j" + string(rune('a'+i))
				records = append(records, "job-id="+id+":ns=test:kind=teleport:ns_state=HYPERSPACE:state="+state+
					":progress_pct=10.00:achieved_consistency=quantum:source_consistency=quantum:finish_time=2026-12-04 01.00.00.000 UTC")
				expected = append(expected, id)
			}

			bw := NewBackupRestoreStatsProcessor(backupState(t))
			keepJobs(intPtr(0))

			var metrics []AerospikeStat
			require.NotPanics(t, func() {
				var err error
				metrics, err = bw.Refresh(nil, map[string]string{key: joinRecords(records...)})
				require.NoError(t, err)
			})

			// every job is reported, even with no COMPLETE job kept
			var ids []string
			stateOf := map[string]string{}
			for _, m := range metrics {
				if m.Context == context && m.Name == STAT_JOB {
					ids = append(ids, m.LabelValues[3])
					stateOf[m.LabelValues[3]] = m.LabelValues[4]
				}
			}
			assert.Equal(t, expected, ids)

			// the state is passed through as it was printed, so a new state can be queried without a release
			for i, state := range states {
				assert.Equal(t, state, stateOf[expected[i]])
			}

			// an unknown consistency level is level 0, and the known fields still arrive
			for _, m := range metrics {
				if m.Name == "achieved_consistency" || m.Name == "source_consistency" {
					assert.Equal(t, 0.0, m.Value)
				}
			}
			assert.Equal(t, len(states), countNamed(metrics, "progress_pct"))
		})
	}
}

// TestStateIsMatchedLooselyForComplete checks the COMPLETE limit also applies to the odd spellings of it.
func TestStateIsMatchedLooselyForComplete(t *testing.T) {
	record := func(id string, state string, finish string) string {
		return "job-id=" + id + ":ns=test:state=" + state + ":finish_time=2026-12-04 " + finish + " UTC"
	}

	bw := NewBackupRestoreStatsProcessor(backupState(t))
	keepJobs(intPtr(1))

	ids := reportedJobsFrom(t, bw, commons.CTX_BACKUP, joinRecords(
		record("new", "COMPLETE", "03.00.00.000"), record("mid", "complete", "02.00.00.000"), record("old", "Complete", "01.00.00.000")))

	assert.Equal(t, []string{"new"}, ids)
}
