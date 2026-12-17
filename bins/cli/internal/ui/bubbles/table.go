package bubbles

import (
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"

	"charm.land/lipgloss/v2"
	"golang.org/x/term"

	"github.com/nuonco/nuon/bins/cli/internal/ui/teaprogram"

	"github.com/nuonco/nuon/pkg/cli/styles"
)

// TableModel represents a data table component
type TableModel struct {
	table       table.Model
	quitting    bool
	interactive bool
	altScreen   bool
}

// NewTableModel creates a new table model
func NewTableModel(data [][]string) TableModel {
	if len(data) == 0 {
		return TableModel{}
	}

	// First row is headers
	headers := data[0]
	rows := data[1:]

	// Create columns from headers
	columns := make([]table.Column, len(headers))
	for i, header := range headers {
		columns[i] = table.Column{
			Title: header,
			Width: calculateColumnWidth(data, i),
		}
	}

	// Create table rows
	tableRows := make([]table.Row, len(rows))
	for i, row := range rows {
		// Ensure row has same length as headers
		tableRow := make(table.Row, len(headers))
		for j, cell := range row {
			if j < len(headers) {
				tableRow[j] = cell
			}
		}
		// Fill empty cells if row is shorter than headers
		for j := len(row); j < len(headers); j++ {
			tableRow[j] = ""
		}
		tableRows[i] = tableRow
	}

	// Calculate total table width from columns
	totalWidth := 0
	for _, col := range columns {
		totalWidth += col.Width + 2 // +2 for cell padding
	}

	t := table.New(
		table.WithColumns(columns),
		table.WithRows(tableRows),
		table.WithFocused(false),
		table.WithWidth(totalWidth),
		table.WithHeight(len(tableRows)+1), // Set height to match number of rows + header
	)

	// Style the table
	s := table.DefaultStyles()
	s.Header = s.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(styles.PrimaryColor).
		BorderBottom(true).
		Bold(true).
		Foreground(styles.PrimaryColor)

	s.Selected = s.Selected.
		Foreground(lipgloss.Color("")).
		Background(lipgloss.Color("")).
		Bold(false)

	t.SetStyles(s)

	return TableModel{
		table:       t,
		interactive: false,
	}
}

// NewInteractiveTableModel creates a new interactive table model
func NewInteractiveTableModel(data [][]string) TableModel {
	model := NewTableModel(data)
	model.interactive = true
	model.altScreen = true
	return model
}

// MaxTableColumnWidth is the maximum display width of a table column before
// truncation.
const MaxTableColumnWidth = 40

// calculateColumnWidth determines appropriate column width
func calculateColumnWidth(data [][]string, columnIndex int) int {
	maxWidth := 10 // minimum width

	for _, row := range data {
		if columnIndex < len(row) {
			// Use lipgloss.Width so ANSI color codes don't inflate the width.
			cellWidth := lipgloss.Width(row[columnIndex])
			if cellWidth > maxWidth {
				maxWidth = cellWidth
			}
		}
	}

	// Cap maximum width
	if maxWidth > MaxTableColumnWidth {
		maxWidth = MaxTableColumnWidth
	}

	return maxWidth
}

// Init initializes the table model
func (m TableModel) Init() tea.Cmd {
	return nil
}

// Update handles messages for the table model
func (m TableModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.table.SetWidth(msg.Width - 4) // Account for padding
		// Only set height to full screen for interactive mode
		if m.interactive {
			m.table.SetHeight(msg.Height - 4)
		}
		return m, nil

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			m.quitting = true
			return m, tea.Quit
		}
	}

	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

// View renders the table
func (m TableModel) View() tea.View {
	if m.quitting {
		return tea.NewView("")
	}

	v := tea.NewView(BaseStyle.Render(m.table.View()))
	if m.altScreen {
		v.AltScreen = true
	}
	return v
}

// TableView provides a high-level interface for rendering tables
type TableView struct{}

// NewTableView creates a new table view
func NewTableView() *TableView {
	return &TableView{}
}

// Render displays a table with the given data
func (v *TableView) Render(data [][]string) {
	if len(data) == 0 {
		noItemsStyle := lipgloss.NewStyle().
			Foreground(styles.SubtleColor).
			Italic(true).
			Padding(1)
		fmt.Println(noItemsStyle.Render("No items found"))
		return
	}

	table := NewTableModel(data)
	fmt.Println(table.viewString())
}

// viewString returns the string content for non-TUI rendering
func (m TableModel) viewString() string {
	return BaseStyle.Render(m.table.View())
}

// RenderPaging displays a table with pagination information.
func (v *TableView) RenderPaging(data [][]string, offset, limit int, hasMore bool) {
	v.RenderPagingWithContext(data, offset, limit, hasMore, "", "")
}

// RenderPagingWithContext displays a table with pagination information and an
// optional right-aligned context hint (e.g. "app: app123"). When both pieces
// fit on one terminal line they are printed on a single row; otherwise only the
// pagination info is shown.
func (v *TableView) RenderPagingWithContext(data [][]string, offset, limit int, hasMore bool, contextLabel, contextValue string) {
	v.Render(data)

	moreText := "no more items available"
	if hasMore {
		moreText = "more items available"
	}
	pagingInfo := fmt.Sprintf("offset %d, limit %d, %s", offset, limit, moreText)

	textStyle := lipgloss.NewStyle().
		Foreground(styles.SubtleColor).
		Italic(true)
	footerStyle := lipgloss.NewStyle().
		Margin(1, 0, 0, 0)

	if contextValue != "" {
		contextText := contextLabel + ": " + contextValue
		if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
			gap := w - len(pagingInfo) - len(contextText) - 2
			if gap >= 2 {
				line := textStyle.Render(pagingInfo) + strings.Repeat(" ", gap) + textStyle.Render(contextText)
				fmt.Println(footerStyle.Render(line))
				return
			}
		}
	}

	fmt.Println(footerStyle.Render(textStyle.Render(pagingInfo)))
}

// RenderTotal renders a table with a total-count footer, for when all results are shown.
func (v *TableView) RenderTotal(data [][]string, total int) {
	v.Render(data)

	textStyle := lipgloss.NewStyle().
		Foreground(styles.SubtleColor).
		Italic(true)
	footerStyle := lipgloss.NewStyle().
		Margin(1, 0, 0, 0)

	fmt.Println(footerStyle.Render(textStyle.Render(fmt.Sprintf("%d total", total))))
}

// RenderInteractive displays an interactive table that users can navigate.
// When interactive is false, it falls back to rendering a static table.
func (v *TableView) RenderInteractive(data [][]string, interactive bool) error {
	if len(data) == 0 {
		noItemsStyle := lipgloss.NewStyle().
			Foreground(styles.SubtleColor).
			Italic(true).
			Padding(1)
		fmt.Println(noItemsStyle.Render("No items found"))
		return nil
	}

	if !interactive {
		v.Render(data)
		return nil
	}

	model := NewInteractiveTableModel(data)
	model.table.Focus()

	program := teaprogram.NewProgram(model)
	_, err := program.Run()
	return err
}

// Print displays a simple message
func (v *TableView) Print(msg string) {
	fmt.Println(BaseStyle.Render(msg))
}

// RenderKeyValue renders key-value pairs in a table format
func (v *TableView) RenderKeyValue(pairs map[string]string) {
	if len(pairs) == 0 {
		v.Print("No data available")
		return
	}

	// Convert to table data
	data := [][]string{{"Key", "Value"}}
	for key, value := range pairs {
		data = append(data, []string{key, value})
	}

	v.Render(data)
}

// RenderMarkdown renders a simple markdown-like table
func RenderMarkdownTable(headers []string, rows [][]string) string {
	if len(headers) == 0 {
		return ""
	}

	var result strings.Builder

	// Calculate column widths
	widths := make([]int, len(headers))
	for i, header := range headers {
		widths[i] = len(header)
	}

	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) && len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}

	// Header
	result.WriteString("|")
	for i, header := range headers {
		result.WriteString(fmt.Sprintf(" %-*s |", widths[i], header))
	}
	result.WriteString("\n")

	// Separator
	result.WriteString("|")
	for _, width := range widths {
		result.WriteString(strings.Repeat("-", width+2) + "|")
	}
	result.WriteString("\n")

	// Data rows
	for _, row := range rows {
		result.WriteString("|")
		for i := 0; i < len(headers); i++ {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			result.WriteString(fmt.Sprintf(" %-*s |", widths[i], cell))
		}
		result.WriteString("\n")
	}

	return result.String()
}
