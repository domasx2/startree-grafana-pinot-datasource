package dataquery

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/data"
	"github.com/startreedata/startree-grafana-pinot-datasource/pkg/pinot"
	"github.com/stretchr/testify/require"
)

func TestBigDecimalTableFrameRoundTrip(t *testing.T) {
	const response = `{"dataSchema":{"columnNames":["appVersion","sampleFactor"],"columnDataTypes":["STRING","BIG_DECIMAL"]},"rows":[["2.2.0","1.0"],["2.3.0","0.5"]]}`
	var result pinot.ResultTable
	decoder := json.NewDecoder(strings.NewReader(response))
	decoder.UseNumber()
	require.NoError(t, decoder.Decode(&result))
	frame, err := ExtractTableDataFrame(&result, "")
	require.NoError(t, err)
	require.Len(t, frame.Fields, 2)
	encoded, err := frame.MarshalArrow()
	require.NoError(t, err)
	restored, err := data.UnmarshalArrowFrame(encoded)
	require.NoError(t, err)
	require.Equal(t, "1.0", restored.Fields[1].At(0))
	require.Equal(t, "0.5", restored.Fields[1].At(1))
}
