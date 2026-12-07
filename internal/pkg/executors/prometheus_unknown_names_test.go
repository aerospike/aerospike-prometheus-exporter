package executors

import (
	"io"
	"net/http/httptest"
	"testing"

	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/commons"
	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/config"
	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/statprocessors"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type namesCollector struct{ names []string }

func (c namesCollector) Describe(chan<- *prometheus.Desc) {}

func (c namesCollector) Collect(ch chan<- prometheus.Metric) {
	for _, name := range c.names {
		PushToPrometheus(statprocessors.AerospikeStat{
			Context:     commons.CTX_RESTORE,
			Name:        name,
			MType:       commons.MetricTypeCounter,
			IsAllowed:   true,
			Value:       1,
			Labels:      []string{commons.METRIC_LABEL_JOB_ID},
			LabelValues: []string{"j1"},
		}, ch)
	}
}

// A stat name the server invents may not be a clean Prometheus name. The scrape must still succeed, and the
// well-formed stats around it must still be served.
func TestScrapeSurvivesOddStatNames(t *testing.T) {
	original := config.Cfg
	t.Cleanup(func() { config.Cfg = original })
	config.Cfg = config.Config{}

	reg := prometheus.NewPedanticRegistry()
	require.NoError(t, reg.Register(namesCollector{names: []string{
		"before", "odd.name[0]", "with space", "9starts_with_digit", "brand-new-setting", "after",
	}}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/metrics", nil)
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(rec, req)

	body, err := io.ReadAll(rec.Result().Body)
	require.NoError(t, err)

	assert.Equal(t, 200, rec.Code, string(body))
	assert.Contains(t, string(body), "aerospike_restore_before{")
	assert.Contains(t, string(body), "aerospike_restore_brand_new_setting{")
	assert.Contains(t, string(body), "aerospike_restore_after{")
}
