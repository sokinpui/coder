package ui

func CalculateVisibleLines(ta ChatTextArea, width int, maxLines int) int {
	return ta.VisibleLineCountAt(width, maxLines)
}
