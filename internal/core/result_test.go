package core

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/mattn/go-runewidth"
)

// fakeQueryResults serves canned GetQueryResults pages to the paginator.
type fakeQueryResults struct {
	pages []*athena.GetQueryResultsOutput
	calls int
}

func (f *fakeQueryResults) GetQueryResults(_ context.Context, _ *athena.GetQueryResultsInput, _ ...func(*athena.Options)) (*athena.GetQueryResultsOutput, error) {
	i := f.calls
	f.calls++
	if i >= len(f.pages) {
		return &athena.GetQueryResultsOutput{}, nil
	}
	return f.pages[i], nil
}

func resultPage(columns []string, rows ...[]*string) *athena.GetQueryResultsOutput {
	meta := &types.ResultSetMetadata{}
	for _, c := range columns {
		meta.ColumnInfo = append(meta.ColumnInfo, types.ColumnInfo{
			Name: aws.String(c),
			Type: aws.String("varchar"),
		})
	}
	rs := &types.ResultSet{ResultSetMetadata: meta}
	for _, r := range rows {
		row := types.Row{}
		for _, v := range r {
			row.Data = append(row.Data, types.Datum{VarCharValue: v})
		}
		rs.Rows = append(rs.Rows, row)
	}
	return &athena.GetQueryResultsOutput{ResultSet: rs}
}

func TestFormatFromPath(t *testing.T) {
	if got := FormatFromPath("out.json"); got != FormatJSON {
		t.Errorf("out.json: got = %v, want %v", got, FormatJSON)
	}
	if got := FormatFromPath("out.JSONL"); got != FormatJSONL {
		t.Errorf("out.JSONL: got = %v, want %v", got, FormatJSONL)
	}
	if got := FormatFromPath("out.tsv"); got != FormatTSV {
		t.Errorf("out.tsv: got = %v, want %v", got, FormatTSV)
	}
	if got := FormatFromPath("out.txt"); got != FormatRaw {
		t.Errorf("out.txt: got = %v, want %v", got, FormatRaw)
	}
	if got := FormatFromPath("result"); got != FormatCSV {
		t.Errorf("no extension: got = %v, want %v", got, FormatCSV)
	}
}

func TestParseFormatRejectsUnknown(t *testing.T) {
	if _, err := ParseFormat("yaml"); err == nil {
		t.Error("got no error for an unknown format, want one")
	}
	f, err := ParseFormat("JSON")
	if err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if f != FormatJSON {
		t.Errorf("got = %v, want %v", f, FormatJSON)
	}
}

func TestFetchResultsSkipsHeaderRowOfDML(t *testing.T) {
	api := &fakeQueryResults{pages: []*athena.GetQueryResultsOutput{
		resultPage([]string{"id", "name"},
			[]*string{aws.String("id"), aws.String("name")},
			[]*string{aws.String("1"), aws.String("alice")},
		),
	}}

	rt, err := FetchResults(context.Background(), api, "abc", types.StatementTypeDml, 0)
	if err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if len(rt.Rows) != 1 {
		t.Fatalf("row count: got = %d, want 1", len(rt.Rows))
	}
	if got := *rt.Rows[0][0]; got != "1" {
		t.Errorf("first value: got = %q, want %q", got, "1")
	}
}

func TestFetchResultsKeepsFirstRowOfUtility(t *testing.T) {
	// SHOW CREATE TABLE and friends do not repeat the column names.
	api := &fakeQueryResults{pages: []*athena.GetQueryResultsOutput{
		resultPage([]string{"createtab_stmt"},
			[]*string{aws.String("CREATE EXTERNAL TABLE t(")},
			[]*string{aws.String(")")},
		),
	}}

	rt, err := FetchResults(context.Background(), api, "abc", types.StatementTypeUtility, 0)
	if err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if len(rt.Rows) != 2 {
		t.Fatalf("row count: got = %d, want 2", len(rt.Rows))
	}
	if got := *rt.Rows[0][0]; got != "CREATE EXTERNAL TABLE t(" {
		t.Errorf("first value: got = %q, want the CREATE statement", got)
	}
}

func TestFetchResultsStopsAtLimit(t *testing.T) {
	api := &fakeQueryResults{pages: []*athena.GetQueryResultsOutput{
		resultPage([]string{"n"},
			[]*string{aws.String("n")},
			[]*string{aws.String("1")},
			[]*string{aws.String("2")},
			[]*string{aws.String("3")},
		),
	}}

	rt, err := FetchResults(context.Background(), api, "abc", types.StatementTypeDml, 2)
	if err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if len(rt.Rows) != 2 {
		t.Errorf("row count: got = %d, want 2", len(rt.Rows))
	}
	if !rt.Truncated {
		t.Error("truncated: got = false, want true")
	}
}

func TestWriteSeparatedEscapesAndBlanksNull(t *testing.T) {
	rt := &ResultTable{
		Columns: []Column{{Name: "a", Type: "varchar"}, {Name: "b", Type: "varchar"}},
		Rows: [][]*string{
			{aws.String(`x,y "z"`), nil},
			{aws.String("line1\nline2"), aws.String("")},
		},
	}
	var buf bytes.Buffer
	if err := writeSeparated(&buf, rt, ','); err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	want := "a,b\n\"x,y \"\"z\"\"\",\n\"line1\nline2\",\n"
	if got := buf.String(); got != want {
		t.Errorf("got = %q, want %q", got, want)
	}
}

func TestWriteJSONUsesColumnTypes(t *testing.T) {
	rt := &ResultTable{
		Columns: []Column{
			{Name: "id", Type: "bigint"},
			{Name: "ratio", Type: "double"},
			{Name: "ok", Type: "boolean"},
			{Name: "name", Type: "varchar"},
			{Name: "missing", Type: "varchar"},
		},
		Rows: [][]*string{{
			aws.String("42"), aws.String("1.5"), aws.String("true"), aws.String("a&b"), nil,
		}},
	}
	var buf bytes.Buffer
	if err := writeJSON(&buf, rt); err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	want := "[\n  {\"id\":42,\"ratio\":1.5,\"ok\":true,\"name\":\"a&b\",\"missing\":null}\n]\n"
	if got := buf.String(); got != want {
		t.Errorf("got = %q, want %q", got, want)
	}
}

func TestWriteJSONWithNoRows(t *testing.T) {
	rt := &ResultTable{Columns: []Column{{Name: "a", Type: "varchar"}}}
	var buf bytes.Buffer
	if err := writeJSON(&buf, rt); err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if got := buf.String(); got != "[]\n" {
		t.Errorf("got = %q, want %q", got, "[]\n")
	}
}

func TestWriteJSONLWritesOneObjectPerLine(t *testing.T) {
	rt := &ResultTable{
		Columns: []Column{{Name: "n", Type: "integer"}},
		Rows:    [][]*string{{aws.String("1")}, {aws.String("2")}},
	}
	var buf bytes.Buffer
	if err := writeJSONL(&buf, rt); err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	want := "{\"n\":1}\n{\"n\":2}\n"
	if got := buf.String(); got != want {
		t.Errorf("got = %q, want %q", got, want)
	}
}

func TestJSONValueFallsBackToString(t *testing.T) {
	got := jsonValue(aws.String("not a number"), "bigint")
	if got != "not a number" {
		t.Errorf("got = %v, want the original string", got)
	}
	if v := jsonValue(nil, "varchar"); v != nil {
		t.Errorf("NULL: got = %v, want nil", v)
	}
}

func TestRenderTableAlignsNumbersRight(t *testing.T) {
	var buf bytes.Buffer
	err := RenderTable(&buf, []string{"NAME", "N"}, [][]string{{"ab", "1"}, {"c", "22"}}, []bool{false, true}, 0)
	if err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	want := "NAME   N\n----  --\nab     1\nc     22\n"
	if got := buf.String(); got != want {
		t.Errorf("got = %q, want %q", got, want)
	}
}

func TestRenderTableTruncatesToWidth(t *testing.T) {
	var buf bytes.Buffer
	long := strings.Repeat("x", 40)
	if err := RenderTable(&buf, []string{"COL"}, [][]string{{long}}, nil, 20); err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		if w := runewidth.StringWidth(line); w > 20 {
			t.Errorf("line %q is %d wide, want at most 20", line, w)
		}
	}
	if !strings.Contains(buf.String(), "…") {
		t.Error("got no ellipsis, want the truncated cell marked")
	}
}

func TestSanitizeCellFoldsNewlines(t *testing.T) {
	if got := SanitizeCell("a\nb\tc"); got != "a b c" {
		t.Errorf("got = %q, want %q", got, "a b c")
	}
}

func TestRenderTableKeepsLongCellsWhenTheWidthAllows(t *testing.T) {
	long := strings.Repeat("x", 76)
	var buf bytes.Buffer
	if err := RenderTable(&buf, []string{"NAME"}, [][]string{{long}}, nil, 200); err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if !strings.Contains(buf.String(), long) {
		t.Error("the long name was cut although it fits the terminal")
	}
}

func TestRenderTableCapsColumnsWhenTheWidthIsUnknown(t *testing.T) {
	long := strings.Repeat("x", 200)
	var buf bytes.Buffer
	if err := RenderTable(&buf, []string{"NAME"}, [][]string{{long}}, nil, 0); err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		if w := runewidth.StringWidth(line); w > maxColumnWidth {
			t.Errorf("line is %d wide, want at most %d", w, maxColumnWidth)
		}
	}
}
