package pinot

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The multi-stage engine returns BIG_DECIMAL for decimal arithmetic such as
// LEAST(GREATEST(COUNT(*) - 29.0, 0.0), 1.0), and quotes the values.
const bigDecimalResponse = `{
	"dataSchema": {"columnNames": ["value"], "columnDataTypes": ["BIG_DECIMAL"]},
	"rows": [["1.5"], ["-0.25"], ["100000000000000000001"], ["9.000000000000000000000000000000"], [null]]
}`

func decodeResultTable(t *testing.T, response string) *ResultTable {
	t.Helper()
	var results ResultTable
	decoder := json.NewDecoder(strings.NewReader(response))
	decoder.UseNumber()
	require.NoError(t, decoder.Decode(&results))
	return &results
}

func TestExtractBigDecimal(t *testing.T) {
	results := decodeResultTable(t, bigDecimalResponse)

	column, err := ExtractColumn(results, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"1.5", "-0.25", "100000000000000000001", "9.000000000000000000000000000000", "0"}, column)

	doubles, err := ExtractColumnAsDoubles(results, 0)
	require.NoError(t, err)
	assert.Equal(t, []float64{1.5, -0.25, 1e20, 9, 0}, doubles)

	labels, err := ExtractColumnAsStrings(results, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"1.5", "-0.25", "100000000000000000001", "9.000000000000000000000000000000", ""}, labels)
}

func TestExtractBigDecimalRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{`"not a number"`, `"1/2"`, `"NaN"`} {
		t.Run(value, func(t *testing.T) {
			results := decodeResultTable(t, `{
				"dataSchema": {"columnNames": ["value"], "columnDataTypes": ["BIG_DECIMAL"]},
				"rows": [["1.0"], [`+value+`]]
			}`)
			_, err := ExtractColumn(results, 0)
			var extractorErr *ExtractorError
			require.ErrorAs(t, err, &extractorErr)
			assert.Equal(t, 1, extractorErr.RowIdx)

			_, err = ExtractColumnAsDoubles(results, 0)
			require.ErrorAs(t, err, &extractorErr)
		})
	}
}
