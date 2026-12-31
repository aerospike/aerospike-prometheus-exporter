package statprocessors

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/commons"

	log "github.com/sirupsen/logrus"
)

const (
	KEY_SERVICE_CONFIG     = "get-config:context=service"
	KEY_SERVICE_STATISTICS = "statistics"
	KEY_SERVICE_LOGS       = "logs"
)

const (
	CMD_INFOKEY_CHECKPOINT_STATUS = "checkpoint-status"
	CMD_INFOKEY_USER_AGENTS       = "user-agents"
	CMD_SMD_INFO                  = "smd-info"
)

type NodeStatsProcessor struct {
	nodeMetrics  map[string]AerospikeStat
	sharedState  *StatProcessorSharedState
	logSinkCount int
}

func NewNodeStatsProcessor(state *StatProcessorSharedState) *NodeStatsProcessor {
	return &NodeStatsProcessor{
		sharedState:  state,
		nodeMetrics:  make(map[string]AerospikeStat),
		logSinkCount: 0,
	}
}

func (sw *NodeStatsProcessor) PassOneKeys() []string {
	if sw.sharedState.CheckpointSaveInProgress {
		log.Tracef("node-passonekeys:nil")
		return nil
	}

	log.Tracef("node-passonekeys:logs")

	return []string{KEY_SERVICE_LOGS}
}

func (sw *NodeStatsProcessor) PassTwoKeys(passOneStats map[string]string) []string {
	passTwoKeys := []string{}
	// add checkpoint-status command if build version is >= 8.2.0.0
	passTwoKeys = sw.appendVersion820Commands(passTwoKeys)
	if sw.sharedState.CheckpointSaveInProgress {
		return passTwoKeys
	}

	// we need to fetch both configs and stat

	// if Logs are configure/present, send individual sink log commands
	sinkCmds := sw.parseLogSinkDetails(passOneStats)

	passTwoKeys = append(passTwoKeys, KEY_SERVICE_CONFIG, KEY_SERVICE_STATISTICS)
	passTwoKeys = append(passTwoKeys, sinkCmds...)

	// add user-agents command if build version is >= 8.1.0.0
	passTwoKeys = sw.appendVersion8100Commands(passTwoKeys)

	log.Tracef("node-passtwokeys:%s", passTwoKeys)

	return passTwoKeys
}

func (sw *NodeStatsProcessor) parseLogSinkDetails(rawMetrics map[string]string) []string {
	logSinkCmds := []string{}

	logSinks := strings.Split(rawMetrics[KEY_SERVICE_LOGS], ";")

	// reset the logSinkCount to 0 always, if server restarts by changing debug level, no need to fetch
	sw.logSinkCount = 0

	// 0:stderr;1:/var/log/aerospike/aerospike.log
	for _, logSink := range logSinks {
		logSinkId := strings.Split(logSink, ":")
		logSinkCmds = append(logSinkCmds, "log/"+logSinkId[0])
		sw.logSinkCount++
	}

	return logSinkCmds
}

// All (allowed/blocked) node stats. Based on the config.Aerospike.NodeMetricsAllowlist, config.Aerospike.NodeMetricsBlocklist.
// var nodeMetrics = make(map[string]AerospikeStat)

func (sw *NodeStatsProcessor) Refresh(infoKeys []string, rawMetrics map[string]string) ([]AerospikeStat, error) {

	log.Tracef("node-configs:%s", rawMetrics[KEY_SERVICE_CONFIG])
	log.Tracef("node-stats:%s", rawMetrics[KEY_SERVICE_STATISTICS])

	// we are sending configs and stats in same refresh call, as both are being sent to prom, instead of doing prom-push in 2 functions
	// handle configs
	var allMetricsToSend = []AerospikeStat{}

	// parse checkpoint-status command if present
	// servers without index-checkpoint-path configured return ERROR:4:'index-checkpoint-path' is not configured
	if _, exists := rawMetrics[CMD_INFOKEY_CHECKPOINT_STATUS]; exists && isValidResponse(rawMetrics[CMD_INFOKEY_CHECKPOINT_STATUS]) {

		checkpointStatusMetrics, checkpointStatusPv := sw.handleCheckpointStatusStats(rawMetrics)
		allMetricsToSend = append(allMetricsToSend, checkpointStatusMetrics...)

		if checkpointStatusPv > 0.0 {
			log.Info("server is in checkpoint-shutdown state")
			return allMetricsToSend, nil
		}
	}

	// Config
	allMetricsToSend = append(allMetricsToSend, sw.handleRefresh(rawMetrics[KEY_SERVICE_CONFIG])...)

	// handle stats
	allMetricsToSend = append(allMetricsToSend, sw.handleRefresh(rawMetrics[KEY_SERVICE_STATISTICS])...)

	// parse logs Sink
	allMetricsToSend = append(allMetricsToSend, sw.handleLogSinkStats(rawMetrics)...)

	// handle user-agents
	if _, exists := rawMetrics[CMD_INFOKEY_USER_AGENTS]; exists {
		allMetricsToSend = append(allMetricsToSend, sw.handleUserAgentsStats(rawMetrics)...)
	}

	// handle smd-info command if present
	if _, exists := rawMetrics[CMD_SMD_INFO]; exists {
		allMetricsToSend = append(allMetricsToSend, sw.handleSmdInfoStats(rawMetrics)...)
	}

	return allMetricsToSend, nil
}

func (sw *NodeStatsProcessor) handleRefresh(rawMetrics string) []AerospikeStat {

	stats := commons.ParseStats(rawMetrics, ";")

	var refreshMetricsToSend = []AerospikeStat{}

	for stat, value := range stats {
		pv, err := commons.TryConvert(value)
		if err != nil {
			continue
		}
		asMetric, exists := sw.nodeMetrics[stat]

		if !exists {
			allowed := isMetricAllowed(commons.CTX_NODE_STATS, stat)
			asMetric = NewAerospikeStat(commons.CTX_NODE_STATS, stat, allowed)
			sw.nodeMetrics[stat] = asMetric
		}

		labels := []string{commons.METRIC_LABEL_CLUSTER_NAME, commons.METRIC_LABEL_SERVICE}
		labelValues := []string{sw.sharedState.ClusterName, sw.sharedState.Service}

		// pushToPrometheus(asMetric, pv, labels, labelsValues)
		asMetric.updateValues(pv, labels, labelValues)
		refreshMetricsToSend = append(refreshMetricsToSend, asMetric)

		// check and if latency benchmarks stat, is it enabled (bool true==1 and false==0 after conversion)
		if isStatLatencyHistRelated(stat) {

			// pv==1 means histogram is enabled
			if pv == 1 {
				latencySubcommand := stat
				if strings.Contains(latencySubcommand, "enable-") {
					latencySubcommand = strings.ReplaceAll(latencySubcommand, "enable-", "")
				}
				// some histogram stats has 'hist-' in the config, but the latency command does not expect hist- when issue the command
				if strings.Contains(latencySubcommand, "hist-") {
					latencySubcommand = strings.ReplaceAll(latencySubcommand, "hist-", "")
				}

				sw.sharedState.ServiceLatencyBenchmarks[stat] = latencySubcommand
			} else {
				// pv==0 means histogram is disabled
				delete(sw.sharedState.ServiceLatencyBenchmarks, stat)
			}
		}
	}

	return refreshMetricsToSend
}

func (sw *NodeStatsProcessor) handleLogSinkStats(rawMetrics map[string]string) []AerospikeStat {

	var refreshMetricsToSend = []AerospikeStat{}

	debugValue := 0.0
	detailValue := 0.0

	// log-sink-ids will be from 0..(n-1)
	for idx := 0; idx < sw.logSinkCount; idx++ {
		logSinkKey := "log/" + strconv.Itoa(idx)
		value := rawMetrics[logSinkKey]

		if strings.Contains(value, ":DEBUG") {
			debugValue = 1.0
		}

		if strings.Contains(value, ":DETAIL") {
			detailValue = 1.0
		}
	}

	labels := []string{commons.METRIC_LABEL_CLUSTER_NAME, commons.METRIC_LABEL_SERVICE}
	labelValues := []string{sw.sharedState.ClusterName, sw.sharedState.Service}

	refreshMetricsToSend = append(refreshMetricsToSend, sw.createNodeStatMetric("pseudo_log_debug", debugValue, labels, labelValues))
	refreshMetricsToSend = append(refreshMetricsToSend, sw.createNodeStatMetric("pseudo_log_detail", detailValue, labels, labelValues))

	return refreshMetricsToSend
}

// handleUserAgentsStats handles the user-agents stats and returns the metrics to send
func (sw *NodeStatsProcessor) handleUserAgentsStats(rawMetrics map[string]string) []AerospikeStat {

	var refreshMetricsToSend = []AerospikeStat{}

	userAgentsMetrics := rawMetrics[CMD_INFOKEY_USER_AGENTS]
	stats := strings.Split(userAgentsMetrics, ";")

	for _, stat := range stats {

		if len(stat) == 0 {
			continue
		}
		// stat = user-agent=MSxhc2FkbS00LjAuMix1bmtub3du:count=1
		clientLibraryVersion, appId, uaClientVersionCount, err := sw.getUserAgentInfo(stat)

		if err != nil {
			continue
		}

		// Count value
		pv, err := commons.TryConvert(uaClientVersionCount)

		if err != nil {
			log.Error("Error converting user agent client version count: ", uaClientVersionCount, " error: ", err)
			continue
		}

		asMetric, exists := sw.nodeMetrics[stat]

		if !exists {
			allowed := isMetricAllowed(commons.CTX_NODE_STATS, stat)
			asMetric = NewAerospikeStat(commons.CTX_NODE_STATS, "user_agent_details", allowed)
			sw.nodeMetrics[stat] = asMetric
		}

		labels := []string{commons.METRIC_LABEL_CLUSTER_NAME, commons.METRIC_LABEL_SERVICE, commons.METRIC_LABEL_UA_CLIENT_LIBRARY_VERSION, commons.METRIC_LABEL_UA_CLIENT_APP_ID}
		labelValues := []string{sw.sharedState.ClusterName, sw.sharedState.Service, clientLibraryVersion, appId}

		asMetric.updateValues(pv, labels, labelValues)
		refreshMetricsToSend = append(refreshMetricsToSend, asMetric)
	}

	return refreshMetricsToSend
}

func (sw *NodeStatsProcessor) getUserAgentInfo(uaKeyWithAllInfo string) (string, string, string, error) {

	clientLibraryVersion, appId := "unknown", "unknown"
	uaClientVersionCount := "0"

	// user-agent=MSxhc2FkbS00LjAuMix1bmtub3du:count=1, first part is user-agent, second part is count
	uaKeyWithAllInfoParts := strings.Split(uaKeyWithAllInfo, ":")

	// SplitN because encoded values can have multiple = signs
	uaKey := strings.SplitN(uaKeyWithAllInfoParts[0], "=", 2)[1]

	uaInfo, err := base64.StdEncoding.DecodeString(uaKey)

	if err != nil {
		log.Error("Error decoding user agent client version: encoded value: ", uaKey, " error: ", err)
		return clientLibraryVersion, appId, uaClientVersionCount, err
	}

	uaInfoValues := strings.Split(string(uaInfo), ",")

	// older clients, apps with no user-agent logic then we get "unknown" values
	// example: 1,go-1.0.0,ape-1.0.0 - for now we are not using userAgentVersion
	if len(uaInfoValues) > 1 {
		clientLibraryVersion = uaInfoValues[1]
	}

	if len(uaInfoValues) > 2 {
		appId = uaInfoValues[2]
	}

	// count value is the second part of the user-agent key
	uaClientVersionCount = strings.SplitN(uaKeyWithAllInfoParts[1], "=", 2)[1]

	return clientLibraryVersion, appId, uaClientVersionCount, nil
}

// append version specific commands to the passTwoKeys
func (sw *NodeStatsProcessor) appendVersion8100Commands(passTwoKeys []string) []string {
	// add user-agents command if build version is >= 8.1.0.0
	ge, err := isBuildVersionGreaterThanOrEqual(sw.sharedState.Build, "8.1.0.0")

	if err != nil {
		return passTwoKeys
	}

	if ge {
		passTwoKeys = append(passTwoKeys, CMD_INFOKEY_USER_AGENTS)
	}

	return passTwoKeys
}

// is server in checkpoint-shutdown state == preview-feature available only is 8.1.3 or greater
func (sw *NodeStatsProcessor) appendVersion820Commands(passTwoKeys []string) []string {
	// add checkpoint-status command if build version is >= 8.2.0.0
	// ge, err := isBuildVersionGreaterThanOrEqual( passOneStats["build"], "8.2.0.0")
	ge, err := isBuildVersionGreaterThanOrEqual(sw.sharedState.Build, "8.2.0")

	if err != nil {
		return passTwoKeys
	}

	if ge {
		if sw.sharedState.CheckpointSaveInProgress {
			passTwoKeys = append(passTwoKeys, CMD_INFOKEY_CHECKPOINT_STATUS)
			return passTwoKeys
		}

		passTwoKeys = append(passTwoKeys, CMD_SMD_INFO, CMD_INFOKEY_CHECKPOINT_STATUS)
	}

	return passTwoKeys
}

func (sw *NodeStatsProcessor) handleCheckpointStatusStats(rawMetrics map[string]string) ([]AerospikeStat, float64) {

	checkpointStatusMetrics := rawMetrics[CMD_INFOKEY_CHECKPOINT_STATUS]

	// 8.2.1 sends is_parked and park_ms once in a node record, add them to each namespace like 8.2.0
	if strings.HasPrefix(checkpointStatusMetrics, "node:is_parked=") {
		nodeStats, namespaces, _ := strings.Cut(strings.TrimPrefix(checkpointStatusMetrics, "node:"), ";")
		checkpointStatusMetrics = nodeStats
		if namespaces != "" {
			checkpointStatusMetrics = strings.ReplaceAll(namespaces, ";", ":"+nodeStats+";") + ":" + nodeStats
		}
	}

	var refreshMetricsToSend = []AerospikeStat{}
	counter := 0.0
	stats := strings.Split(checkpointStatusMetrics, ";")

	// test:state=none:files_completed=0:files_total=0:is_parked=false:park_ms=0;
	// test_two:state=none:files_completed=0:files_total=0:is_parked=false:park_ms=0;
	// bar:state=none:files_completed=0:files_total=0:is_parked=false:park_ms=0
	// if server is normal, checkpoint-status simply returns is_parked=false:park_ms=0
	labels := []string{commons.METRIC_LABEL_CLUSTER_NAME, commons.METRIC_LABEL_SERVICE, commons.METRIC_LABEL_NS, commons.METRIC_LABEL_CHECKPOINT_STATUS}
	for _, stat := range stats {

		if len(stat) == 0 {
			log.Debug("checkpoint-status stat is empty: ", stat)
			continue
		}

		// no namespace is checkpointing (e.g. all-flash or skip-checkpoint), server returns only node-level is_parked=false:park_ms=0
		if strings.HasPrefix(stat, "is_parked=") {
			// Checkpoint save is in progress in case of all-flash or skip-checkpoint on evry namespace
			if strings.HasPrefix(stat, "is_parked=true") {
				counter++
			}
			continue
		}

		values := strings.SplitN(stat, ":", 2)
		if len(values) < 2 {
			log.Debug("checkpoint-status record has no stats: ", stat)
			continue
		}

		ns := values[0]
		cpstats := commons.ParseStats(values[1], ":")

		cpstatus := cpstats["state"]

		// if server runs normally, checkpoint-status will be "none" for given namespace
		// we using state here as it will have multiple values like "", none, etc.,
		// is-parked only will come after the completing -- still can we use is-parked for this ?
		if cpstatus != "none" {
			counter++
		}

		// test:state=none:files_completed=0:files_total=0:is_parked=false:park_ms=0;
		for k, v := range cpstats {
			// we dont return state as metric, only is-parked and park-ms
			if k == "state" {
				continue
			}

			pv, err := commons.TryConvert(v)

			if err != nil {
				log.Error("Error converting value in checkpoint-status, key ", k, " value: ", v, " error: ", err)
				continue
			}

			metricName := fmt.Sprintf("checkpoint_%s", k)

			labelValues := []string{sw.sharedState.ClusterName, sw.sharedState.Service, ns, cpstatus}

			refreshMetricsToSend = append(refreshMetricsToSend, sw.createNodeStatMetric(metricName, pv, labels, labelValues))
		}
	}

	return refreshMetricsToSend, counter
}

func (sw *NodeStatsProcessor) handleSmdInfoStats(rawMetrics map[string]string) []AerospikeStat {
	var refreshMetricsToSend = []AerospikeStat{}

	smdInfoMetrics := rawMetrics[CMD_SMD_INFO]

	if !isValidResponse(rawMetrics[CMD_SMD_INFO]) {
		return refreshMetricsToSend
	}

	stats := strings.Split(smdInfoMetrics, ";")

	// smd-info will be a string of group and command separated key=value pairs
	// example: smd:n_pending_sets=0,n_events=0,n_nodes=1,principal=BB9893EEA6E4B96,initial_sync_done=true,mixed_cluster=false,cluster_key=3F6AF2E3A109,compression_hit_pct=0.000,compression_bytes_saved=0,compression_fallbacks=0;
	// evict:committed_key=0,committed_tid=0,n_keys=0,state=pr,settled=true;
	// roster:committed_key=0,committed_tid=0,n_keys=0,state=pr,settled=true;
	// security:committed_key=0,committed_tid=0,n_keys=0,state=pr,settled=true;
	labels := []string{commons.METRIC_LABEL_CLUSTER_NAME, commons.METRIC_LABEL_SERVICE, commons.METRIC_LABEL_SMD_GROUP}

	for _, stat := range stats {
		if stat == "" {
			continue
		}
		smd_info_parts := strings.Split(stat, ":")
		smd_group_key := strings.ToLower(smd_info_parts[0])

		smd_value_pairs := commons.ParseStats(smd_info_parts[1], ",")
		if smd_group_key == "smd" {
			for statName, value := range smd_value_pairs {

				if statName == "principal" || statName == "cluster_key" {
					continue
				}

				pv, err := commons.TryConvert(value)

				if err != nil {
					log.Error("Error converting value in smd-info, key ", statName, " value: ", value, " error: ", err)
					continue
				}
				labelValues := []string{sw.sharedState.ClusterName, sw.sharedState.Service, smd_group_key}

				metricName := fmt.Sprintf("smd_%s", statName)
				asMetric := sw.createNodeStatMetric(metricName, pv, labels, labelValues)
				refreshMetricsToSend = append(refreshMetricsToSend, asMetric)

			}

		} else {

			pv, err := commons.TryConvert(smd_value_pairs["settled"])

			if err != nil {
				log.Error("Error converting value in smd-info, group ", smd_group_key, " error: ", err)
				continue
			}

			labelValues := []string{sw.sharedState.ClusterName, sw.sharedState.Service, smd_group_key}

			metricName := fmt.Sprintf("smd_%s_settled", smd_group_key)
			asMetric := sw.createNodeStatMetric(metricName, pv, labels, labelValues)

			refreshMetricsToSend = append(refreshMetricsToSend, asMetric)
		}

	}

	return refreshMetricsToSend

}

// comoon function to create node stats metrics
func (sw *NodeStatsProcessor) createNodeStatMetric(statName string,
	statValue float64, labels []string, labelValues []string) AerospikeStat {
	asMetric, exists := sw.nodeMetrics[statName]

	if !exists {
		allowed := isMetricAllowed(commons.CTX_NODE_STATS, statName)
		asMetric = NewAerospikeStat(commons.CTX_NODE_STATS, statName, allowed)
		sw.nodeMetrics[statName] = asMetric
	}

	asMetric.updateValues(statValue, labels, labelValues)

	return asMetric

}
