package pinot

import (
	"encoding/json"
	"math"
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
	// big.Rat and strconv accept these, but Pinot never returns them for a BIG_DECIMAL.
	for _, value := range []string{`"not a number"`, `"1/2"`, `"NaN"`, `"Infinity"`, `"0x1p2"`, `"0b10"`, `"1_000"`, `"1e"`, `"."`, `""`, `" 1"`} {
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

func TestExtractBigDecimalNotation(t *testing.T) {
	results := decodeResultTable(t, `{
		"dataSchema": {"columnNames": ["value"], "columnDataTypes": ["BIG_DECIMAL"]},
		"rows": [["1E+20"], ["+.5"], ["5."], ["-2.5e-3"], ["1e1000000"], ["-1e1000000"], ["1e-1000000"]]
	}`)

	// Table results keep the text, without expanding the exponent.
	column, err := ExtractColumn(results, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"1E+20", "+.5", "5.", "-2.5e-3", "1e1000000", "-1e1000000", "1e-1000000"}, column)

	// A value beyond the float64 range becomes an infinity, as for a DOUBLE column.
	doubles, err := ExtractColumnAsDoubles(results, 0)
	require.NoError(t, err)
	assert.Equal(t, []float64{1e20, 0.5, 5, -0.0025, math.Inf(1), math.Inf(-1), 0}, doubles)
}
