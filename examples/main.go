package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/dataframe"
	"github.com/caerbannogwhite/enchanter/io"
)

const (
	data1 = `
name,surname,age,junior,department,salary band
Alice,C,29,F,HR,4
John,Doe,30,true,IT,2
Bob,Smith,31,F,IT,4
Jane,H,25,false,IT,4
Mary,Jane,28,false,IT,3
Oliver,C,32,true,HR,1
Ursula,Alle,27,f,Business,4
Charlie,Brown,33,False,Business,2
Eve,Black,26,F,Business,3
Frank,White,34,T,Business,1
Anna,Green,39,f,Operations,4
`

	data2 = `
department,number of employees,budget
IT,4,100000
HR,2,50000
Business,4,100000
Operations,5,250000
`
)

var ctx = enchanter.NewContext()

func Example01() {
	dataframe.ReadCsv(ctx).
		SetReader(strings.NewReader(data1)).
		SetDelimiter(',').
		SetHeader(true).
		Read().
		Select("department", "age", "junior", "salary band").
		GroupBy("department").
		Agg(dataframe.Max("age"), dataframe.Min("salary band"), dataframe.Mean("junior"), dataframe.Count()).
		Run().
		PPrint(
			dataframe.NewPPrintParams().
				SetUseLipGloss(true).
				SetWidth(130).
				SetNRows(50))

	// Output:
	//   DataFrame: 4 rows, 5 columns
	// ╭────────────┬──────────┬──────────────────┬──────────────┬───────╮
	// │ department │ max(age) │ min(salary band) │ mean(junior) │ n     │
	// ├────────────┼──────────┼──────────────────┼──────────────┼───────┤
	// │ String     │ Int64    │ Int64            │ Float64      │ Int64 │
	// ├────────────┼──────────┼──────────────────┼──────────────┼───────┤
	// │ Business   │       34 │                1 │       0.2500 │     4 │
	// │ HR         │       32 │                1 │       0.5000 │     2 │
	// │ IT         │       31 │                2 │       0.2500 │     4 │
	// │ Operations │       39 │                4 │            0 │     1 │
	// ╰────────────┴──────────┴──────────────────┴──────────────┴───────╯
}

func Example02() {
	employees := dataframe.ReadCsv(ctx).
		SetReader(strings.NewReader(data1)).
		SetDelimiter(',').
		SetHeader(true).
		Read()

	departments := dataframe.ReadCsv(ctx).
		SetReader(strings.NewReader(data2)).
		SetDelimiter(',').
		SetHeader(true).
		Read()

	departments.PPrint(dataframe.NewPPrintParams())

	employees.Join(dataframe.JoinLeft, departments, "department").
		PPrint(dataframe.NewPPrintParams())
}

func Example03() {
	df := dataframe.ReadCsv(ctx).
		SetReader(strings.NewReader(data1)).
		SetDelimiter(',').
		SetHeader(true).
		Read()

	df.Filter(
		df.Col("age").Ge(30).
			And(df.Col("junior").
				Or(df.Col("department").Eq("Business")))).
		PPrint(dataframe.NewPPrintParams())
}

func Example04() {
	x := `
a,b
1,2
2,2
3,3
3,4
4,4
`

	y := `
a,b
1,2
2,2
2,3
3,3
4,4
`

	ppp := dataframe.NewPPrintParams()

	dfX := dataframe.ReadCsv(ctx).
		SetReader(strings.NewReader(x)).
		SetDelimiter(',').
		SetHeader(true).
		Read()

	dfY := dataframe.ReadCsv(ctx).
		SetReader(strings.NewReader(y)).
		SetDelimiter(',').
		SetHeader(true).
		Read()

	dfX.Join(dataframe.JoinInner, dfY, "a", "b").
		PPrint(ppp)

	dfX.Join(dataframe.JoinLeft, dfY, "a", "b").
		PPrint(ppp)

	dfX.Join(dataframe.JoinRight, dfY, "a", "b").
		PPrint(ppp)

	dfX.Join(dataframe.JoinOuter, dfY, "a", "b").
		PPrint(ppp)
}

func Example05() {
	dataframe.ReadXpt(ctx).
		SetPath("../testdata/CDBRFS90.XPT").
		// SetPath("../testdata/xpt_test_mixed.xpt").
		SetVersion(io.XPT_VERSION_9).
		// SetMaxObservations(10).
		Read().
		Slice(0, 100).

		// to SAS XPT
		// ToXpt().
		// SetPath("../testdata/mixed_out.XPT").
		// SetVersion(XPT_VERSION_9).
		// Write().

		// to Excel
		// ToXlsx().
		// SetPath("../testdata/test.xlsx").
		// SetSheet("test").
		// SetNaText("").
		// Write().

		// to HTML
		// ToHtml().
		// SetPath("../testdata/test.html").
		// SetDataTable(true).
		// SetNaText("-").
		// SetNewLine("\n").
		// SetIndent("  ").
		// Write().

		// to JSON
		// ToJson().
		// SetPath("../testdata/test.json").
		// Write().

		// Pretty print
		PPrint(
			dataframe.NewPPrintParams().
				SetUseLipGloss(true).
				SetWidth(200).
				SetNRows(10))
}

func Example06() {
	df := dataframe.ReadCsv(ctx).
		SetNullValues(true).
		// SetRows(20).
		SetPath(filepath.Join("..", "testdata", "G1_1e4_1e2_10_0.csv")).
		Read()

	df.PPrint(dataframe.NewPPrintParams().SetNRows(10).SetUseLipGloss(true))

	df = df.GroupBy("id6").
		Agg(dataframe.Sum("v1"), dataframe.Sum("v2"), dataframe.Sum("v3")).
		RemoveNAs(true).
		Run().
		PPrint(dataframe.NewPPrintParams().SetNRows(10).SetUseLipGloss(true))

	fmt.Println(df.Agg(dataframe.Sum("sum(v1)")).Run().Col("sum(sum(v1))"))
}

func main() {
	fmt.Println("Example01:")
	Example01()

	fmt.Println("Example02:")
	Example02()

	fmt.Println("Example03:")
	Example03()

	fmt.Println("Example04:")
	Example04()

	fmt.Println("Example05:")
	Example05()

	fmt.Println("Example06:")
	Example06()
}
