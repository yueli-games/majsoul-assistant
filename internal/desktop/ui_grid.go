package desktop

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Filters index into the immutable snapshot. No server-side searches.
func searchIndex(q *ui.Signal[string], n int, lookup func(int) (uint64, string), include func(int) bool) *ui.Memo[[]int] {
	return ui.NewMemoFunc(func() []int {
		var visible []int
		text := strings.ToLower(strings.TrimSpace(q.Get()))
		for i := range n {
			if include != nil && !include(i) {
				continue
			}
			id, name := lookup(i)
			if text == "" || strings.Contains(strings.ToLower(name), text) || strings.Contains(strconv.FormatUint(id, 10), text) {
				visible = append(visible, i)
			}
		}
		return visible
	}, slices.Equal[[]int])
}

func searchBox(q *ui.Signal[string], label string, visible *ui.Memo[[]int], n int) {
	ui.TextInput(q).Placeholder(label).Label(label).Style(flex(), fieldStyle())
	ui.Text(func() string { return fmt.Sprintf("%d / %d", len(visible.Get()), n) }).Style(s.TextColor(gold), s.FontSize(14))
}

// List virtualizes rows of whole cards, including the last, partial row.
// A row key is the first original item index, unique even after filtering.
func cardGrid(label string, visible func() []int, cols int, height, gap float32, card func(int)) {
	ui.Show(func() bool { return len(visible()) == 0 }, func() {
		ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text("没有匹配的内容，试试其他名称或编号").Style(s.TextColor(soft), s.FontSize(14))
		})
	}, func() {
		rows := func() [][]int { return slices.Collect(slices.Chunk(visible(), cols)) }
		ui.List(rows, func(row []int) int { return row[0] }, func(row []int, _ ui.ListRow) {
			ui.Row().Style(fullRow(gap), s.Height(height+gap), s.Padding(0, 8, gap, 1)).Children(func() {
				for _, idx := range row {
					card(idx)
				}
				for i := len(row); i < cols; i++ {
					ui.Box().Style(flex())
				}
			})
		}).RowHeight(height+gap).Label(label).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
	})
}
