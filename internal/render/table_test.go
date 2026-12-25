package render

import (
	"slices"
	"testing"
)

// How a table is laid out, beside the goldens "table" and "table-too-wide"
// and the copy's TestCopyTable: the prefix of its first row and of the
// others, the width where the columns give way to one line per row, what a
// cell is measured by, and rows with cells missing or extra.
func TestTableLayout(t *testing.T) {
	const (
		inList = "> - | aa bb | cc |\n>   |---|---|\n>   | dd ee | ff |\n>   | gg | hh |"
		three  = "| a | b | c |\n|---|---|---|\n| 1 | 2 | 3 |"
	)
	for _, c := range []struct {
		name  string
		text  string
		width int
		want  []string
	}{
		{"in a list: the bullet on the first line only", inList, 14, []string{
			"▏ │ • aa  │ cc",
			"▏ │   bb  │ ",
			"▏ │   ────┼───",
			"▏ │   dd  │ ff",
			"▏ │   ee  │ ",
			"▏ │   gg  │ hh",
		}},
		{"in a list, one line per row", inList, 11, []string{
			"▏ │ • aa bb",
			"▏ │   │ cc",
			"▏ │   dd ee",
			"▏ │   │ ff",
			"▏ │   gg │",
			"▏ │   hh",
		}},
		{"two tables of one column in a list: no line overwrites another's",
			"> - | a |\n>   |---|\n>   | b |\n>   | c |\n>\n>   | dddddd |\n>   |---|\n>   | e |", 40, []string{
				"▏ │ • a",
				"▏ │   ──",
				"▏ │   b",
				"▏ │   c",
				"▏ │   dddddd",
				"▏ │   ──────",
				"▏ │   e",
			}},
		{"two cells for each column just fit", three, 14, []string{
			"▏ a  │ b  │ c",
			"▏ ───┼────┼───",
			"▏ 1  │ 2  │ 3",
		}},
		{"one cell less", three, 13, []string{
			"▏ a │ b │ c",
			"▏ 1 │ 2 │ 3",
		}},
		{"a tab counts as the spaces drawn", "| a\tb | c |\n|---|---|\n| 1 | 2 |", 40, []string{
			"▏ a   b │ c",
			"▏ ──────┼───",
			"▏ 1     │ 2",
		}},
		{"a mark never joins the cell before", "| **e** | \u0301x |\n|---|---|\n| e | **y** |\n| \u0301z | w |", 40, []string{
			"▏ e  │ ◌\u0301x",
			"▏ ───┼───",
			"▏ e  │ y",
			"▏ ◌\u0301z │ w",
		}},
		{"rows with a cell missing, empty or too many", "| a | b |\n|---|---|\n| 1 |\n|  | 2 |\n| 1 | 2 | 3 |", 40, []string{
			"▏ a  │ b",
			"▏ ───┼───",
			"▏ 1  │ ",
			"▏    │ 2",
			"▏ 1  │ 2",
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := Options{Width: c.width}
			got := Body(Message{Text: c.text, Markdown: true}, o)
			for _, l := range got {
				checkLine(t, l, o)
			}
			if got := texts(got); !slices.Equal(got, c.want) {
				t.Errorf("got\n%q, want\n%q", got, c.want)
			}
		})
	}
}
