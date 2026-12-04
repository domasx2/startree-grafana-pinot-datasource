package pinot

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// defaultIfNil returns the value cast to type T, or defaultVal if v is nil.
// This generic helper prevents panics from type assertions on nil interface values.
func defaultIfNil[T any](v interface{}, defaultVal T) T {
	if v == nil {
		return defaultVal
	}

	val, ok := v.(T)
	if ok {
		return val
	}

	// If type doesn’t match, return default
	return defaultVal
}

// https://docs.pinot.apache.org/configuration-reference/schema

const (
	DataTypeInt         = "INT"
	DataTypeLong        = "LONG"
	DataTypeFloat       = "FLOAT"
	DataTypeDouble      = "DOUBLE"
	DataTypeBoolean     = "BOOLEAN"
	DataTypeTimestamp   = "TIMESTAMP"
	DataTypeString      = "STRING"
	DataTypeStringArray = "STRING_ARRAY"
	DataTypeFloatArray  = "FLOAT_ARRAY"
	DataTypeJson        = "JSON"
	DataTypeBytes       = "BYTES"
	DataTypeBigDecimal  = "BIG_DECIMAL"
	DataTypeMap         = "MAP"
)

type ExtractorError struct {
	ColumnIdx int
	RowIdx    int
	Err       error
}

func (x *ExtractorError) Unwrap() error { return x.Err }

func (x *ExtractorError) Error() string {
	return fmt.Sprintf("failed to decode value at row %d, column %d: %v", x.RowIdx, x.ColumnIdx, x.Err)
}

func IsNumericDataType(dataType string) bool {
	switch dataType {
	case DataTypeInt, DataTypeLong, DataTypeFloat, DataTypeDouble, DataTypeBigDecimal:
		return true
	default:
		return false
	}
}

func GetColumnName(resultTable *ResultTable, colIdx int) (string, error) {
	if colIdx > len(resultTable.DataSchema.ColumnNames) {
		return "", fmt.Errorf("column index %d out of range", colIdx)
	}
	return resultTable.DataSchema.ColumnNames[colIdx], nil
}

func GetColumnIdx(resultTable *ResultTable, colName string) (int, error) {
	for idx := range resultTable.DataSchema.ColumnNames {
		if resultTable.DataSchema.ColumnNames[idx] == colName {
			return idx, nil
		}
	}
	return -1, fmt.Errorf("column %s not found", colName)
}

func GetTimeColumnFormat(tableSchema TableSchema, timeColumn string) (DateTimeFormat, error) {
	for _, dtField := range tableSchema.DateTimeFieldSpecs {
		if dtField.Name == timeColumn {
			return ParseDateTimeFormat(dtField.Format)
		}
	}
	if name := tableSchema.TimeFieldSpec.Name(); name != "" && name == timeColumn {
		return ParseDateTimeFormat(tableSchema.TimeFieldSpec.Format())
	}
	return DateTimeFormat{}, fmt.Errorf("column `%s` is not a date time column", timeColumn)
}

// IsEmpty reports whether the schema declares no columns at all (e.g. it could not be fetched).
func (x TableSchema) IsEmpty() bool {
	return len(x.DimensionFieldSpecs) == 0 && len(x.MetricFieldSpecs) == 0 &&
		len(x.DateTimeFieldSpecs) == 0 && len(x.ComplexFieldSpecs) == 0 && x.TimeFieldSpec.Name() == ""
}

// ColumnDataType returns the data type of a column declared anywhere in the schema.
func (x TableSchema) ColumnDataType(column string) (string, bool) {
	for _, spec := range x.DateTimeFieldSpecs {
		if spec.Name == column {
			return spec.DataType, true
		}
	}
	for _, spec := range x.DimensionFieldSpecs {
		if spec.Name == column {
			return spec.DataType, true
		}
	}
	for _, spec := range x.MetricFieldSpecs {
		if spec.Name == column {
			return spec.DataType, true
		}
	}
	for _, spec := range x.ComplexFieldSpecs {
		if spec.Name == column {
			return spec.DataType, true
		}
	}
	if spec := x.TimeFieldSpec.spec(); spec != nil && spec.Name == column {
		return spec.DataType, true
	}
	return "", false
}

// DefaultTimeColumn returns the table's primary time column: the table config's
// segmentsConfig.timeColumnName when set, otherwise the schema's only date time column.
func DefaultTimeColumn(tableSchema TableSchema, tableConfigs ListTableConfigsResponse) (string, error) {
	for _, tableType := range []TableType{TableTypeOffline, TableTypeRealTime} {
		if name := tableConfigs[tableType].SegmentsConfig.TimeColumnName; name != "" {
			return name, nil
		}
	}

	var candidates []string
	for _, spec := range tableSchema.DateTimeFieldSpecs {
		candidates = append(candidates, spec.Name)
	}
	if name := tableSchema.TimeFieldSpec.Name(); name != "" {
		candidates = append(candidates, name)
	}
	switch len(candidates) {
	case 1:
		return candidates[0], nil
	case 0:
		return "", errors.New("the table has no time column; pass the column explicitly, e.g. $__timeFilter(\"ts\")")
	default:
		return "", fmt.Errorf("the table has several time columns (%s) and no segmentsConfig.timeColumnName; pass the column explicitly, e.g. $__timeFilter(\"%s\")",
			strings.Join(candidates, ", "), candidates[0])
	}
}

// ExtractColumn extracts a column from the table.
// The column data type is mapped to the corresponding golang type.
func ExtractColumn(results *ResultTable, colIdx int) (any, error) {
	colDataType := results.DataSchema.ColumnDataTypes[colIdx]
	switch colDataType {
	case DataTypeBoolean:
		return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) (bool, error) {
			return defaultIfNil[bool](results.Rows[rowIdx][colIdx], false), nil
		})
	case DataTypeInt:
		return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) (int32, error) {
			val, err := defaultIfNil[json.Number](results.Rows[rowIdx][colIdx], json.Number("0")).Int64()
			if err != nil {
				return 0, err
			}
			if val < math.MinInt32 || val > math.MaxInt32 {
				return 0, fmt.Errorf("value %d out of range for INT column", val)
			}
			return int32(val), nil
		})
	case DataTypeLong:
		return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) (int64, error) {
			return defaultIfNil[json.Number](results.Rows[rowIdx][colIdx], json.Number("0")).Int64()
		})
	case DataTypeFloat:
		return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) (float32, error) {
			val, err := extractDouble(results.Rows[rowIdx][colIdx])
			return float32(val), err
		})
	case DataTypeDouble:
		return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) (float64, error) {
			return extractDouble(results.Rows[rowIdx][colIdx])
		})
	case DataTypeBigDecimal:
		// Pinot quotes BIG_DECIMAL values (ref: https://github.com/apache/pinot/issues/8418).
		// Keep Pinot's text so no precision is lost; it may hold a fraction.
		return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) (string, error) {
			val := defaultIfNil[string](results.Rows[rowIdx][colIdx], "0")
			return val, validateBigDecimal(val)
		})
	case DataTypeString:
		return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) (string, error) {
			return defaultIfNil[string](results.Rows[rowIdx][colIdx], ""), nil
		})
	case DataTypeStringArray:
		return extractArrayColumn(results, colIdx, "string", func(element any) bool {
			_, ok := element.(string)
			return ok
		})
	case DataTypeFloatArray:
		return extractArrayColumn(results, colIdx, "float", func(element any) bool {
			switch v := element.(type) {
			case json.Number:
				return true
			case string:
				// Pinot quotes non-finite floats.
				return v == "NaN" || v == "Infinity" || v == "-Infinity"
			default:
				return false
			}
		})
	case DataTypeBytes:
		return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) ([]byte, error) {
			return hex.DecodeString(results.Rows[rowIdx][colIdx].(string))
		})
	case DataTypeJson:
		return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) (json.RawMessage, error) {
			return json.RawMessage(defaultIfNil[string](results.Rows[rowIdx][colIdx], "null")), nil
		})
	case DataTypeTimestamp:
		return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) (time.Time, error) {
			val := results.Rows[rowIdx][colIdx]
			if val == nil {
				return time.Time{}, nil
			}
			return ParseJodaTime(val.(string))
		})
	case DataTypeMap:
		// ref: https://github.com/apache/pinot/pull/13906
		return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) (map[string]any, error) {
			return defaultIfNil[map[string]any](results.Rows[rowIdx][colIdx], nil), nil
		})
	default:
		return nil, &ExtractorError{
			ColumnIdx: colIdx,
			RowIdx:    0,
			Err:       fmt.Errorf("unknown data type `%s`", colDataType),
		}
	}
}

// extractArrayColumn encodes each array cell as JSON.
// Null cells are encoded as `null` so they remain distinct from empty arrays.
func extractArrayColumn(results *ResultTable, colIdx int, elemType string, isValid func(any) bool) ([]json.RawMessage, error) {
	return extractTypedColumn(results.RowCount(), colIdx, func(rowIdx int) (json.RawMessage, error) {
		value := results.Rows[rowIdx][colIdx]
		if value == nil {
			return json.RawMessage("null"), nil
		}
		values, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("expected %s array, got %T", elemType, value)
		}
		for idx, element := range values {
			if !isValid(element) {
				return nil, fmt.Errorf("expected %s at array index %d, got %T", elemType, idx, element)
			}
		}
		return json.Marshal(values)
	})
}

func ParseJodaTime(ts string) (time.Time, error) {
	return time.Parse("2006-01-02 15:04:05", ts)
}

// ExtractColumnAsDoubles returns the column as a slice of float64.
// Returns an error if the column is not a numeric type.
func ExtractColumnAsDoubles(results *ResultTable, colIdx int) ([]float64, error) {
	colDataType := results.DataSchema.ColumnDataTypes[colIdx]
	switch colDataType {
	case DataTypeInt, DataTypeLong, DataTypeFloat, DataTypeDouble:
		return extractTypedColumn[float64](results.RowCount(), colIdx, func(rowIdx int) (float64, error) {
			return extractDouble(results.Rows[rowIdx][colIdx])
		})
	case DataTypeBigDecimal:
		return extractTypedColumn[float64](results.RowCount(), colIdx, func(rowIdx int) (float64, error) {
			return parseBigDecimalAsDouble(defaultIfNil[string](results.Rows[rowIdx][colIdx], "0"))
		})
	default:
		return nil, errors.New("not a numeric column")
	}
}

// bigDecimalPattern is the plain or scientific notation of a Java BigDecimal.
// A grammar check, unlike big.Rat, never expands an exponent such as 1e1000000.
var bigDecimalPattern = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)

func validateBigDecimal(s string) error {
	if !bigDecimalPattern.MatchString(s) {
		return fmt.Errorf("invalid BIG_DECIMAL value %q", s)
	}
	return nil
}

func parseBigDecimalAsDouble(s string) (float64, error) {
	if err := validateBigDecimal(s); err != nil {
		return 0, err
	}
	val, err := strconv.ParseFloat(s, 64)
	// Beyond the float64 range ParseFloat returns a signed infinity or zero, as a DOUBLE column would hold.
	if errors.Is(err, strconv.ErrRange) {
		return val, nil
	}
	return val, err
}

func extractDouble(v interface{}) (float64, error) {
	if v == nil {
		return math.NaN(), nil
	}
	if rawVal, ok := v.(string); ok {
		switch rawVal {
		case "-Infinity":
			return math.Inf(-1), nil
		case "Infinity":
			return math.Inf(1), nil
		case "NaN":
			return math.NaN(), nil
		}
	}
	return v.(json.Number).Float64()
}

// ExtractColumnAsStrings returns the column as a slice of strings.
// Non-string types are coerced into strings.
func ExtractColumnAsStrings(results *ResultTable, colIdx int) ([]string, error) {
	colDataType := results.DataSchema.ColumnDataTypes[colIdx]
	switch colDataType {
	case DataTypeFloat, DataTypeDouble:
		// Parse the floats to standardize the format.
	case DataTypeInt, DataTypeLong:
		return extractTypedColumn[string](results.RowCount(), colIdx, func(rowIdx int) (string, error) {
			return defaultIfNil[json.Number](results.Rows[rowIdx][colIdx], json.Number("0")).String(), nil
		})
	case DataTypeString, DataTypeJson, DataTypeTimestamp, DataTypeBigDecimal:
		return extractTypedColumn[string](results.RowCount(), colIdx, func(rowIdx int) (string, error) {
			return defaultIfNil[string](results.Rows[rowIdx][colIdx], ""), nil
		})
	}

	col, err := ExtractColumn(results, colIdx)
	if err != nil {
		return nil, err
	}

	vals := make([]string, results.RowCount())
	switch rawVals := col.(type) {
	case []float32:
		for i := range rawVals {
			vals[i] = fmt.Sprintf("%v", rawVals[i])
		}
	case []float64:
		for i := range rawVals {
			vals[i] = fmt.Sprintf("%v", rawVals[i])
		}
	case []bool:
		for i := range rawVals {
			vals[i] = fmt.Sprintf("%v", rawVals[i])
		}
	case []json.RawMessage:
		for i := range rawVals {
			vals[i] = string(rawVals[i])
		}
	case [][]byte:
		for i := range rawVals {
			vals[i] = string(rawVals[i])
		}
	case []map[string]any:
		for i := range rawVals {
			valJson, _ := json.Marshal(rawVals[i])
			vals[i] = string(valJson)
		}
	}
	return vals, nil
}

// ExtractColumnAsExprs returns the column as a slice of SQL expressions representing the column value.
// Strings will be single-quoted. Numbers and booleans are unquoted.
func ExtractColumnAsExprs(results *ResultTable, colIdx int) ([]string, error) {
	colDataType := results.DataSchema.ColumnDataTypes[colIdx]
	switch colDataType {
	case DataTypeStringArray, DataTypeFloatArray:
		return nil, fmt.Errorf("%s SQL expressions are not supported", colDataType)
	case DataTypeInt, DataTypeLong, DataTypeFloat, DataTypeDouble:
		return extractTypedColumn[string](results.RowCount(), colIdx, func(rowIdx int) (string, error) {
			if str, ok := (results.Rows[rowIdx][colIdx]).(string); ok {
				return StringLiteralExpr(str).String(), nil
			}
			return defaultIfNil[json.Number](results.Rows[rowIdx][colIdx], json.Number("0")).String(), nil
		})
	case DataTypeString, DataTypeJson, DataTypeBytes, DataTypeBigDecimal:
		return extractTypedColumn[string](results.RowCount(), colIdx, func(rowIdx int) (string, error) {
			return StringLiteralExpr(defaultIfNil[string](results.Rows[rowIdx][colIdx], "")).String(), nil
		})
	}

	col, err := ExtractColumn(results, colIdx)
	if err != nil {
		return nil, err
	}

	exprs := make([]string, results.RowCount())
	switch rawVals := col.(type) {
	case []time.Time:
		for i := range rawVals {
			exprs[i] = fmt.Sprintf("%d", rawVals[i].UnixMilli())
		}
	case []bool:
		for i := range rawVals {
			exprs[i] = fmt.Sprintf("%v", rawVals[i])
		}
	}
	return exprs, nil
}

// ExtractColumnAsTime returns the column as a slice of time.Time.
// If the column type is LONG, then the value is parsed using the provided format.
// Returns an error if the column type is not LONG or TIMESTAMP.
func ExtractColumnAsTime(results *ResultTable, colIdx int, format DateTimeFormat) ([]time.Time, error) {
	parseLong := func(v int64) time.Time {
		switch format.Unit {
		case TimeUnitDays:
			return time.Unix(86400*v*format.Size, 0).UTC()
		case TimeUnitHours:
			return time.Unix(3600*v*format.Size, 0).UTC()
		case TimeUnitMinutes:
			return time.Unix(60*v*format.Size, 0).UTC()
		case TimeUnitSeconds:
			return time.Unix(v*format.Size, 0).UTC()
		case TimeUnitMilliseconds:
			return time.UnixMilli(v * format.Size).UTC()
		case TimeUnitMicroseconds:
			return time.UnixMicro(v * format.Size).UTC()
		default:
			return time.Unix(0, v*format.Size).UTC()
		}
	}

	col, err := ExtractColumn(results, colIdx)
	if err != nil {
		return nil, err
	}

	switch rawVals := col.(type) {
	case []int64:
		exprs := make([]time.Time, results.RowCount())
		for i := range rawVals {
			exprs[i] = parseLong(rawVals[i])
		}
		return exprs, nil
	case []time.Time:
		return rawVals, nil
	default:
		return nil, errors.New("not a timestamp column")
	}
}

// DecodeJsonFromColumn decodes each value in the column as type V.
// Returns the first error encountered.
// Returns an error if the column type is not STRING, BYTES, or JSON.
func DecodeJsonFromColumn[V any](results *ResultTable, colIdx int) ([]V, error) {
	colDataType := results.DataSchema.ColumnDataTypes[colIdx]
	switch colDataType {
	case DataTypeString, DataTypeJson, DataTypeBytes:
		break
	default:
		return nil, errors.New("column does not contain json")
	}

	decode := func(src []byte, dest *V, rowIdx int) error {
		decoder := json.NewDecoder(bytes.NewReader(src))
		decoder.UseNumber()
		if err := decoder.Decode(&dest); err != nil {
			return &ExtractorError{
				ColumnIdx: colIdx,
				RowIdx:    rowIdx,
				Err:       err,
			}
		}
		return nil
	}

	col, err := ExtractColumn(results, colIdx)
	if err != nil {
		return nil, err
	}

	vals := make([]V, results.RowCount())
	switch rawVals := col.(type) {
	case []string:
		for i := range rawVals {
			if err = decode([]byte(rawVals[i]), &vals[i], i); err != nil {
				return nil, err
			}
		}
	case []json.RawMessage:
		for i := range rawVals {
			if err = decode(rawVals[i], &vals[i], i); err != nil {
				return nil, err
			}
		}
	case [][]byte:
		for i := range rawVals {
			if err = decode(rawVals[i], &vals[i], i); err != nil {
				return nil, err
			}
		}
	}
	return vals, nil
}

// Aliases keep complex union terms compatible with Grafana's source scanner.
type (
	bytesColumnValue     = []byte
	timestampColumnValue = time.Time
	jsonColumnValue      = json.RawMessage
	mapColumnValue       = map[string]any
)

type NativeColumnType interface {
	int32 | int64 | float32 | float64 | bool | string | bytesColumnValue | timestampColumnValue | jsonColumnValue | mapColumnValue
}

func extractTypedColumn[V NativeColumnType](rowCount int, colIdx int, getter func(rowIdx int) (V, error)) ([]V, error) {
	values := make([]V, rowCount)
	for rowIdx := 0; rowIdx < rowCount; rowIdx++ {
		val, err := getter(rowIdx)
		if err != nil {
			return nil, &ExtractorError{
				ColumnIdx: colIdx,
				RowIdx:    rowIdx,
				Err:       err,
			}
		}
		values[rowIdx] = val
	}
	return values, nil
}

func GetDistinctValues[T comparable](vals []T) []T {
	observed := make(map[T]struct{})
	var result []T
	for _, val := range vals {
		if _, ok := observed[val]; !ok {
			result = append(result, val)
			observed[val] = struct{}{}
		}
	}
	return result[:]
}
