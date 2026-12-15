package ui

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sahilm/fuzzy"
	"github.com/sokinpui/coder/internal/ui/markdown"
)

type SelectorItem struct {
	ID          string
	Title       string
	Description string
	Badge       string
	SearchText  string
	GroupID     string
	Data        any
}

type SelectorModel struct {
	Tag                string
	Title              string
	Items              []SelectorItem
	FilteredItems      []SelectorItem
	Selected           map[string]struct{}
	Cursor             int
	Anchor             int
	Offset             int
	ScrollOff          int
	IsSelecting        bool
	SearchInput        textinput.Model
	ShowSearch         bool
	IsSearching        bool
	Tabs               []string
	ActiveTab          int
	GGPressed          bool
	Width              int
	Height             int
	CustomWidth        int
	CustomHeight       int
	ShowPreview        bool
	PreviewTitle       string
	PreviewDescription string
	PreviewContent     string
	PreviewOffset      int
	IsLoading          bool
	MultiSelect        bool

	OnConfirm      func(m Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd)
	OnCancel       func(m Model) (tea.Model, tea.Cmd)
	OnTabChange    func(m Model, newTab int) (tea.Model, tea.Cmd)
	OnCursorChange func(m Model, current *SelectorItem) Model
	KeyHandler     func(m Model, key tea.KeyPressMsg) (tea.Model, tea.Cmd, bool)
}

func NewSelector() SelectorModel {
	ti := textinput.New()
	ti.Placeholder = "Search..."
	ti.Prompt = ""
	ti.CharLimit = 156

	s := SelectorModel{
		SearchInput: ti,
		Selected:    make(map[string]struct{}),
	}
	s.RefreshTheme()
	return s
}

func (s *SelectorModel) RefreshTheme() {
	styles := s.SearchInput.Styles()
	styles.Focused.Placeholder = SearchPlaceholderStyle
	styles.Blurred.Placeholder = SearchPlaceholderStyle
	s.SearchInput.SetStyles(styles)
}

func (s *SelectorModel) SetItems(items []SelectorItem) {
	s.Items = items
	s.UpdateFilter()
}

func (s *SelectorModel) UpdateFilter() {
	query := strings.TrimSpace(s.SearchInput.Value())
	if query == "" {
		s.FilteredItems = s.Items
	} else {
		targets := make([]string, len(s.Items))
		for i, item := range s.Items {
			if item.SearchText != "" {
				targets[i] = item.SearchText
			} else if item.Description != "" {
				targets[i] = item.Title + " " + item.Description
			} else {
				targets[i] = item.Title
			}
		}
		matches := fuzzy.Find(query, targets)
		sort.Slice(matches, func(i, j int) bool {
			return matches[i].Index < matches[j].Index
		})
		s.FilteredItems = make([]SelectorItem, len(matches))
		for i, m := range matches {
			s.FilteredItems[i] = s.Items[m.Index]
		}
	}

	if s.Cursor >= len(s.FilteredItems) {
		s.Cursor = max(0, len(s.FilteredItems)-1)
	}
	if s.Offset > s.Cursor {
		s.Offset = s.Cursor
	}
}

func (s *SelectorModel) GetSelectedItems() []SelectorItem {
	if s.IsSelecting && len(s.FilteredItems) > 0 {
		start := min(s.Anchor, s.Cursor)
		end := max(s.Anchor, s.Cursor)
		if start < 0 {
			start = 0
		}
		if end >= len(s.FilteredItems) {
			end = len(s.FilteredItems) - 1
		}
		rangeItems := s.FilteredItems[start : end+1]
		groupIDs := make(map[string]struct{})
		for _, it := range rangeItems {
			if it.GroupID != "" {
				groupIDs[it.GroupID] = struct{}{}
			}
		}
		if len(groupIDs) == 0 {
			return rangeItems
		}
		rangeIDs := make(map[string]struct{}, len(rangeItems))
		for _, r := range rangeItems {
			rangeIDs[r.ID] = struct{}{}
		}
		seen := make(map[string]struct{}, len(rangeItems))
		var res []SelectorItem
		for _, it := range s.FilteredItems {
			if _, ok := seen[it.ID]; ok {
				continue
			}
			_, inRange := rangeIDs[it.ID]
			inGroup := false
			if it.GroupID != "" {
				_, inGroup = groupIDs[it.GroupID]
			}
			if inRange || inGroup {
				seen[it.ID] = struct{}{}
				res = append(res, it)
			}
		}
		return res
	}

	if s.MultiSelect && len(s.Selected) > 0 {
		var res []SelectorItem
		for _, it := range s.Items {
			if _, ok := s.Selected[it.ID]; ok {
				res = append(res, it)
			}
		}
		return res
	}

	if len(s.FilteredItems) > 0 && s.Cursor < len(s.FilteredItems) {
		primary := s.FilteredItems[s.Cursor]
		if primary.GroupID == "" {
			return []SelectorItem{primary}
		}
		var res []SelectorItem
		for _, it := range s.FilteredItems {
			if it.GroupID == primary.GroupID {
				res = append(res, it)
			}
		}
		return res
	}
	return nil
}

func (s *SelectorModel) GetPrimaryItem() *SelectorItem {
	if len(s.FilteredItems) > 0 && s.Cursor < len(s.FilteredItems) {
		return &s.FilteredItems[s.Cursor]
	}
	return nil
}

func (s *SelectorModel) View(main *Model) string {
	var header strings.Builder
	var topTitle string

	if s.ShowPreview {
		if s.Title != "" {
			topTitle = PaletteHeaderStyle.Render(s.Title)
		}
		if s.ShowSearch {
			header.WriteString(s.SearchInput.View())
			header.WriteString("\n\n")
		}
	} else if len(s.Tabs) > 0 {
		if s.Title != "" {
			header.WriteString(PaletteHeaderStyle.Render(s.Title))
			header.WriteString("\n")
		}
		for i, tab := range s.Tabs {
			tabStr := fmt.Sprintf("[ %s ]", tab)
			if i == s.ActiveTab {
				header.WriteString(ActiveTabStyle.Render(tabStr))
			} else {
				header.WriteString(TabStyle.Render(tabStr))
			}
			if i < len(s.Tabs)-1 {
				header.WriteString("  ")
			}
		}
		if s.IsSearching {
			header.WriteString("   Search: " + s.SearchInput.View())
		}
		header.WriteString("\n")
	} else if s.ShowSearch {
		if s.Title != "" {
			header.WriteString(PaletteHeaderStyle.Render(s.Title))
			header.WriteString("\n")
		}
		header.WriteString(s.SearchInput.View())
		header.WriteString("\n\n")
	} else if s.Title != "" {
		header.WriteString(PaletteHeaderStyle.Render(s.Title))
		header.WriteString("\n")
	}

	var listBuf strings.Builder
	if s.IsLoading {
		spinnerView := "•"
		if main != nil {
			spinnerView = main.Chat.Spinner.View()
		}
		listBuf.WriteString(fmt.Sprintf("  %s Loading files...\n", spinnerView))
	} else if len(s.FilteredItems) == 0 {
		listBuf.WriteString("  No matching items.\n")
	} else {
		maxItems := max(5, s.Height-6)
		if s.ShowPreview {
			availHeight := max(6, s.Height-2)
			if topTitle != "" {
				availHeight = max(4, availHeight-lipgloss.Height(topTitle))
			}
			maxItems = max(3, availHeight-3)
		}
		scrollOff := min(max(0, s.ScrollOff), max(0, (maxItems-1)/2))
		if s.Cursor < s.Offset+scrollOff {
			s.Offset = s.Cursor - scrollOff
		} else if s.Cursor >= s.Offset+maxItems-scrollOff {
			s.Offset = s.Cursor - maxItems + scrollOff + 1
		}
		maxOffset := max(0, len(s.FilteredItems)-maxItems)
		s.Offset = clamp(s.Offset, 0, maxOffset)
		start := s.Offset
		end := min(start+maxItems, len(s.FilteredItems))

		selectedSet := make(map[string]struct{})
		if s.IsSelecting {
			for _, item := range s.GetSelectedItems() {
				selectedSet[item.ID] = struct{}{}
			}
		} else if s.MultiSelect {
			selectedSet = s.Selected
		}

		activeGroupID := ""
		if !s.IsSelecting && s.Cursor >= 0 && s.Cursor < len(s.FilteredItems) {
			activeGroupID = s.FilteredItems[s.Cursor].GroupID
		}

		innerWidth := max(20, s.Width-PaletteContainerStyle.GetHorizontalFrameSize())
		itemWidth := innerWidth
		if s.ShowPreview {
			leftWidth := (innerWidth * 45) / 100
			itemWidth = max(15, leftWidth-2)
		}
		for i := start; i < end; i++ {
			item := s.FilteredItems[i]
			isCursor := i == s.Cursor
			_, isSelected := selectedSet[item.ID]
			isGroupMember := !isCursor && activeGroupID != "" && item.GroupID == activeGroupID

			cursorPrefix := "  "
			if isCursor {
				cursorPrefix = "▸ "
			} else if isGroupMember {
				cursorPrefix = "• "
			}

			checkPrefix := ""
			if s.IsSelecting || (s.MultiSelect && len(s.Selected) > 0) {
				if isSelected {
					checkPrefix = "[✓] "
				} else {
					checkPrefix = "[ ] "
				}
			}

			badgeStr := ""
			if item.Badge != "" {
				badgeStr = item.Badge + " "
			}

			desc := strings.TrimSpace(item.Description)
			prefix := cursorPrefix + checkPrefix + badgeStr
			prefixW := lipgloss.Width(prefix)
			contentW := max(5, itemWidth-prefixW)
			titleW := lipgloss.Width(item.Title)
			descW := lipgloss.Width(desc)

			var line string
			switch {
			case s.ShowPreview || desc == "":
				title := ansi.Truncate(item.Title, contentW, "...")
				if isCursor || isSelected {
					line = PaletteSelectedItemStyle.Render(prefix + title)
				} else if isGroupMember {
					line = PaletteGroupMemberStyle.Render(prefix + title)
				} else {
					line = prefix + PaletteItemStyle.Render(title)
				}
			case titleW+2+descW <= contentW:
				if isCursor || isSelected {
					line = PaletteSelectedItemStyle.Render(prefix+item.Title) + "  " + PaletteDescriptionStyle.Render(desc)
				} else if isGroupMember {
					line = PaletteGroupMemberStyle.Render(prefix+item.Title) + "  " + PaletteDescriptionStyle.Render(desc)
				} else {
					line = prefix + PaletteItemStyle.Render(item.Title) + "  " + PaletteDescriptionStyle.Render(desc)
				}
			case descW <= 22 && contentW > descW+12:
				title := ansi.Truncate(item.Title, contentW-descW-2, "...")
				if isCursor || isSelected {
					line = PaletteSelectedItemStyle.Render(prefix+title) + "  " + PaletteDescriptionStyle.Render(desc)
				} else if isGroupMember {
					line = PaletteGroupMemberStyle.Render(prefix+title) + "  " + PaletteDescriptionStyle.Render(desc)
				} else {
					line = prefix + PaletteItemStyle.Render(title) + "  " + PaletteDescriptionStyle.Render(desc)
				}
			case contentW > titleW+5:
				availForDesc := contentW - titleW - 2
				descText := ansi.Truncate(desc, availForDesc, "...")
				if isCursor || isSelected {
					line = PaletteSelectedItemStyle.Render(prefix+item.Title) + "  " + PaletteDescriptionStyle.Render(descText)
				} else if isGroupMember {
					line = PaletteGroupMemberStyle.Render(prefix+item.Title) + "  " + PaletteDescriptionStyle.Render(descText)
				} else {
					line = prefix + PaletteItemStyle.Render(item.Title) + "  " + PaletteDescriptionStyle.Render(descText)
				}
			default:
				title := ansi.Truncate(item.Title, contentW, "...")
				if isCursor || isSelected {
					line = PaletteSelectedItemStyle.Render(prefix + title)
				} else if isGroupMember {
					line = PaletteGroupMemberStyle.Render(prefix + title)
				} else {
					line = prefix + PaletteItemStyle.Render(title)
				}
			}

			listBuf.WriteString(line)
			listBuf.WriteString("\n")
		}
	}

	contentParts := []string{header.String(), strings.TrimRight(listBuf.String(), "\n")}

	if s.ShowPreview {
		return s.renderSplitView(topTitle, header.String(), listBuf.String())
	}

	content := lipgloss.JoinVertical(lipgloss.Left, contentParts...)
	return PaletteContainerStyle.Width(s.Width).Render(content)
}

func (s *SelectorModel) renderSplitView(topTitle, leftHeaderStr, listStr string) string {
	innerWidth := max(30, s.Width-6)
	innerHeight := max(10, s.Height-2)
	if topTitle != "" {
		innerHeight = max(6, innerHeight-lipgloss.Height(topTitle))
	}
	leftWidth := (innerWidth * 45) / 100
	gapWidth := 2
	rightWidth := innerWidth - leftWidth - gapWidth

	contentParts := []string{leftHeaderStr, strings.TrimRight(listStr, "\n")}
	leftContent := lipgloss.JoinVertical(lipgloss.Left, contentParts...)
	leftPane := lipgloss.NewStyle().Width(leftWidth).Height(innerHeight).Render(leftContent)

	previewInnerWidth := max(10, rightWidth-4)

	titleText := s.PreviewTitle
	descText := s.PreviewDescription
	if (titleText == "" || descText == "") && len(s.FilteredItems) > 0 && s.Cursor < len(s.FilteredItems) {
		item := s.FilteredItems[s.Cursor]
		if titleText == "" {
			titleText = item.Title
		}
		if descText == "" {
			descText = item.Description
		}
	}

	var descLines []string
	if titleText != "" {
		descLines = append(descLines, PreviewTitleStyle.MaxWidth(previewInnerWidth).Render(titleText))
	}
	if descText != "" {
		descLines = append(descLines, PreviewDescriptionStyle.MaxWidth(previewInnerWidth).Render(descText))
	}

	var rightPane string
	if len(descLines) == 0 {
		previewInnerHeight := max(4, innerHeight-2)
		rightPane = s.renderPreviewBox(previewInnerWidth, previewInnerHeight)
	} else {
		descContent := strings.Join(descLines, "\n")
		actualDescLines := len(strings.Split(descContent, "\n"))
		descContentHeight := min(actualDescLines, max(1, (innerHeight-6)/2))
		previewContentHeight := max(2, innerHeight-4-descContentHeight)

		descBox := PreviewBoxStyle.
			Width(previewInnerWidth).
			Height(descContentHeight).
			Render(descContent)

		previewBox := s.renderPreviewBox(previewInnerWidth, previewContentHeight)
		rightPane = lipgloss.JoinVertical(lipgloss.Left, descBox, previewBox)
	}

	combined := lipgloss.JoinHorizontal(lipgloss.Top, leftPane, strings.Repeat(" ", gapWidth), rightPane)
	if topTitle != "" {
		combined = lipgloss.JoinVertical(lipgloss.Left, topTitle, combined)
	}
	return PaletteContainerStyle.Width(s.Width).Render(combined)
}

func (s *SelectorModel) renderPreviewBox(innerWidth, innerHeight int) string {
	var rightBuf strings.Builder
	if strings.TrimSpace(s.PreviewContent) == "" {
		rightBuf.WriteString(ToolMutedStyle.Render("No preview available."))
	} else {
		rendered := markdown.Render(s.PreviewContent, innerWidth)
		lines := strings.Split(rendered, "\n")
		bodyMaxLines := max(1, innerHeight)
		maxStart := max(0, len(lines)-bodyMaxLines)
		startLine := clamp(s.PreviewOffset, 0, maxStart)
		endLine := min(startLine+bodyMaxLines, len(lines))
		rightBuf.WriteString(strings.Join(lines[startLine:endLine], "\n"))
	}

	return PreviewBoxStyle.
		Width(innerWidth).
		Height(innerHeight).
		Render(rightBuf.String())
}

type SelectorOverlay struct{}

func (s *SelectorOverlay) IsVisible(main *Model) bool {
	return main.ActiveOverlay == overlaySelector
}

func (s *SelectorOverlay) View(main *Model) string {
	return renderSelectorModal(main, &main.Selector, main.renderView())
}

func renderSelectorModal(main *Model, sel *SelectorModel, bg string) string {
	if sel == nil {
		return bg
	}
	maxWidth := max(40, main.Width-4)
	maxHeight := max(10, main.Height-4)

	modalWidth := min(132, maxWidth)
	modalHeight := min(30, maxHeight)
	if sel.ShowPreview {
		modalWidth = max(60, min((main.Width*9)/10, maxWidth))
		modalHeight = max(18, min((main.Height*85)/100, maxHeight))
	}
	if sel.CustomWidth > 0 {
		modalWidth = min(sel.CustomWidth, maxWidth)
	}
	if sel.CustomHeight > 0 {
		modalHeight = min(sel.CustomHeight, maxHeight)
	}
	sel.Width = modalWidth
	sel.Height = modalHeight
	if sel.ShowPreview {
		sel.SearchInput.SetWidth(max(10, (modalWidth*45/100)-12))
	} else {
		sel.SearchInput.SetWidth(max(10, modalWidth-PaletteContainerStyle.GetHorizontalFrameSize()-2))
	}

	content := sel.View(main)
	if content == "" {
		return bg
	}
	return OverlayCenter(content, bg)
}
