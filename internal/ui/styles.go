package ui

import (
	"strings"
	"sync/atomic"

	"charm.land/lipgloss/v2"
	"github.com/sokinpui/coder/internal/config"
)

type Theme struct {
	Name               string
	IsDark             bool
	Background         string
	Foreground         string
	UserBg             string
	CommandBg          string
	ErrorBg            string
	SelectedBg         string
	SelectionBg        string
	DiffAddFg          string
	DiffAddBg          string
	DiffDelFg          string
	DiffDelBg          string
	InitText           string
	DirectoryText      string
	UserBorder         string
	ImageText          string
	ImageBorder        string
	CommandBorder      string
	CommandError       string
	CompactedHeader    string
	ToolCall           string
	ToolArg            string
	ToolSuccess        string
	ToolError          string
	ToolMuted          string
	ToolResult         string
	Status             string
	ModelInfo          string
	TokenCount         string
	StatusBarMsg       string
	StatusBarTitle     string
	AskingStatus       string
	ThinkingStatus     string
	GeneratingStatus   string
	ThinkingText       string
	ContainerBorder    string
	PaletteHeader      string
	PaletteItem        string
	PaletteSelected    string
	PaletteGroupMember string
	PaletteDescription string
	Tab                string
	ActiveTab          string
	SearchPlaceholder  string
	PreviewTitle       string
	PreviewDescription string
	SpinnerDot1        string
	SpinnerDot2        string
	SpinnerDot3        string
}

var DarkTheme = Theme{
	Name:               config.ThemeDark,
	IsDark:             true,
	SelectionBg:        "#585858",
	DiffAddFg:          "78",
	DiffAddBg:          "#1E3A2F",
	DiffDelFg:          "196",
	DiffDelBg:          "#4B2529",
	InitText:           "244",
	DirectoryText:      "39",
	UserBorder:         "244",
	ImageText:          "244",
	ImageBorder:        "244",
	CommandBorder:      "99",
	CommandError:       "9",
	CompactedHeader:    "214",
	ToolCall:           "221",
	ToolArg:            "15",
	ToolSuccess:        "78",
	ToolError:          "196",
	ToolMuted:          "244",
	ToolResult:         "244",
	Status:             "208",
	ModelInfo:          "69",
	TokenCount:         "78",
	StatusBarMsg:       "51",
	StatusBarTitle:     "228",
	AskingStatus:       "228",
	ThinkingStatus:     "213",
	GeneratingStatus:   "51",
	ThinkingText:       "244",
	ContainerBorder:    "240",
	PaletteHeader:      "240",
	PaletteItem:        "244",
	PaletteSelected:    "51",
	PaletteGroupMember: "117",
	PaletteDescription: "240",
	Tab:                "240",
	ActiveTab:          "228",
	SearchPlaceholder:  "240",
	PreviewTitle:       "228",
	PreviewDescription: "246",
	SpinnerDot1:        "250",
	SpinnerDot2:        "244",
	SpinnerDot3:        "238",
}

var DarkClassicTheme = Theme{
	Name:               config.ThemeDarkClassic,
	IsDark:             true,
	SelectionBg:        "#585858",
	DiffAddFg:          "78",
	DiffDelFg:          "196",
	InitText:           "244",
	DirectoryText:      "39",
	UserBorder:         "244",
	ImageText:          "244",
	ImageBorder:        "244",
	CommandBorder:      "99",
	CommandError:       "9",
	CompactedHeader:    "214",
	ToolCall:           "221",
	ToolArg:            "15",
	ToolSuccess:        "78",
	ToolError:          "196",
	ToolMuted:          "244",
	ToolResult:         "244",
	Status:             "208",
	ModelInfo:          "69",
	TokenCount:         "78",
	StatusBarMsg:       "51",
	StatusBarTitle:     "228",
	AskingStatus:       "228",
	ThinkingStatus:     "213",
	GeneratingStatus:   "51",
	ThinkingText:       "244",
	ContainerBorder:    "240",
	PaletteHeader:      "240",
	PaletteItem:        "244",
	PaletteSelected:    "51",
	PaletteGroupMember: "117",
	PaletteDescription: "240",
	Tab:                "240",
	ActiveTab:          "228",
	SearchPlaceholder:  "240",
	PreviewTitle:       "228",
	PreviewDescription: "246",
	SpinnerDot1:        "250",
	SpinnerDot2:        "244",
	SpinnerDot3:        "238",
}

var LightTheme = Theme{
	Name:               config.ThemeLight,
	IsDark:             false,
	Background:         "#EBE8E0",
	Foreground:         "#33322E",
	CommandBg:          "#E6E2D9",
	ErrorBg:            "#F0DFDD",
	SelectedBg:         "#DAD5CA",
	SelectionBg:        "#C9C4B8",
	DiffAddFg:          "#1E5B3A",
	DiffAddBg:          "#D3E6D8",
	DiffDelFg:          "#962A2A",
	DiffDelBg:          "#EED5D3",
	InitText:           "#6B6962",
	DirectoryText:      "#355F8A",
	UserBorder:         "#CCC7BA",
	ImageText:          "#6B6962",
	ImageBorder:        "#CCC7BA",
	CommandBorder:      "#685D8E",
	CommandError:       "#A83C35",
	CompactedHeader:    "#825327",
	ToolCall:           "#825327",
	ToolArg:            "#33322E",
	ToolSuccess:        "#346E4D",
	ToolError:          "#A83C35",
	ToolMuted:          "#6B6962",
	ToolResult:         "#52504A",
	Status:             "#A85428",
	ModelInfo:          "#355F8A",
	TokenCount:         "#346E4D",
	StatusBarMsg:       "#2B6A70",
	StatusBarTitle:     "#2A2926",
	AskingStatus:       "#825327",
	ThinkingStatus:     "#685D8E",
	GeneratingStatus:   "#355F8A",
	ThinkingText:       "#6B6962",
	ContainerBorder:    "#CCC7BA",
	PaletteHeader:      "#6B6962",
	PaletteItem:        "#33322E",
	PaletteSelected:    "#2A2926",
	PaletteGroupMember: "#2B6A70",
	PaletteDescription: "#6B6962",
	Tab:                "#6B6962",
	ActiveTab:          "#2A2926",
	SearchPlaceholder:  "#85837C",
	PreviewTitle:       "#2A2926",
	PreviewDescription: "#52504A",
	SpinnerDot1:        "#ABA89E",
	SpinnerDot2:        "#6B6962",
	SpinnerDot3:        "#33322E",
}

var AlabasterTheme = Theme{
	Name:               config.ThemeAlabaster,
	IsDark:             false,
	Background:         "#FFFFFF",
	Foreground:         "#000000",
	UserBg:             "#F3F3F3",
	CommandBg:          "#F0F0F0",
	ErrorBg:            "#FBE9E7",
	SelectedBg:         "#BFDBFE",
	SelectionBg:        "#D4D4D4",
	DiffAddFg:          "#448C27",
	DiffAddBg:          "#E9F5E6",
	DiffDelFg:          "#AA3731",
	DiffDelBg:          "#FBE9E7",
	InitText:           "#555555",
	DirectoryText:      "#325CC0",
	UserBorder:         "#C4C4C4",
	ImageText:          "#666666",
	ImageBorder:        "#C4C4C4",
	CommandBorder:      "#7A3E9D",
	CommandError:       "#AA3731",
	CompactedHeader:    "#CB9000",
	ToolCall:           "#325CC0",
	ToolArg:            "#000000",
	ToolSuccess:        "#448C27",
	ToolError:          "#AA3731",
	ToolMuted:          "#666666",
	ToolResult:         "#333333",
	Status:             "#AA3731",
	ModelInfo:          "#325CC0",
	TokenCount:         "#448C27",
	StatusBarMsg:       "#007ACC",
	StatusBarTitle:     "#000000",
	AskingStatus:       "#CB9000",
	ThinkingStatus:     "#7A3E9D",
	GeneratingStatus:   "#007ACC",
	ThinkingText:       "#666666",
	ContainerBorder:    "#BFBFBF",
	PaletteHeader:      "#444444",
	PaletteItem:        "#000000",
	PaletteSelected:    "#000000",
	PaletteGroupMember: "#0083B2",
	PaletteDescription: "#666666",
	Tab:                "#777777",
	ActiveTab:          "#007ACC",
	SearchPlaceholder:  "#777777",
	PreviewTitle:       "#000000",
	PreviewDescription: "#444444",
	SpinnerDot1:        "#AAAAAA",
	SpinnerDot2:        "#777777",
	SpinnerDot3:        "#000000",
}

var darkTheme atomic.Bool
var activeTheme atomic.Value

func init() {
	darkTheme.Store(true)
	ApplyTheme(DarkTheme)
}

func ResolveTheme(mode string, terminalIsDark bool) Theme {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case config.ThemeDark:
		return DarkTheme
	case config.ThemeDarkClassic:
		return DarkClassicTheme
	case config.ThemeLight:
		return LightTheme
	case config.ThemeAlabaster:
		return AlabasterTheme
	default:
		if terminalIsDark {
			return DarkTheme
		}
		return LightTheme
	}
}

func ActiveTheme() Theme {
	if t, ok := activeTheme.Load().(Theme); ok {
		return t
	}
	return DarkTheme
}

func ApplyTheme(t Theme) {
	darkTheme.Store(t.IsDark)
	activeTheme.Store(t)

	InitMessageStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.InitText)).
		Italic(true).
		Padding(0, 1).
		Bold(true)

	DirectoryWelcomeStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.DirectoryText)).
		Italic(true).
		Padding(0, 1).
		Bold(true)

	UserInputStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(t.UserBorder)).
		Padding(0, 1)
	if t.UserBg != "" {
		UserInputStyle = UserInputStyle.Background(lipgloss.Color(t.UserBg))
	}
	if t.Foreground != "" {
		UserInputStyle = UserInputStyle.Foreground(lipgloss.Color(t.Foreground))
	}

	ImageMessageStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Foreground(lipgloss.Color(t.ImageText)).
		BorderForeground(lipgloss.Color(t.ImageBorder)).
		Padding(0, 1)

	CommandInputStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(t.CommandBorder)).
		Padding(0, 1)
	if t.CommandBg != "" {
		CommandInputStyle = CommandInputStyle.Background(lipgloss.Color(t.CommandBg))
	}
	if t.Foreground != "" {
		CommandInputStyle = CommandInputStyle.Foreground(lipgloss.Color(t.Foreground))
	}

	CommandResultStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(t.CommandBorder)).
		Padding(0, 1).
		BorderTop(false).
		BorderBottom(false).
		BorderRight(false)

	CommandErrorStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(t.CommandError)).
		Foreground(lipgloss.Color(t.CommandError)).
		Padding(0, 1)
	if t.ErrorBg != "" {
		CommandErrorStyle = CommandErrorStyle.Background(lipgloss.Color(t.ErrorBg))
	}

	ToolCallStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.ToolCall)).
		Bold(true)

	ToolCallArgStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.ToolArg))

	ToolSuccessStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.ToolSuccess))

	ToolErrorStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.ToolError)).
		Bold(true)

	ToolMutedStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.ToolMuted))

	ToolResultStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.ToolResult))

	DiffAddStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.DiffAddFg))
	if t.DiffAddBg != "" {
		DiffAddStyle = DiffAddStyle.Background(lipgloss.Color(t.DiffAddBg))
	}

	DiffDeleteStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.DiffDelFg))
	if t.DiffDelBg != "" {
		DiffDeleteStyle = DiffDeleteStyle.Background(lipgloss.Color(t.DiffDelBg))
	}

	CompactedSummaryHeaderStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.CompactedHeader)).
		Bold(true)

	StatusStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(t.Status))
	ModelInfoStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(t.ModelInfo))
	TokenCountStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(t.TokenCount))

	StatusBarMsgStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.StatusBarMsg))

	StatusBarTitleStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.StatusBarTitle)).
		Bold(true)

	AskingStatusStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.AskingStatus)).
		Italic(true)

	ThinkingStatusStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.ThinkingStatus)).
		Italic(true)

	GeneratingStatusStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.GeneratingStatus)).
		Italic(true)

	ThinkingTextStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.ThinkingText)).
		Italic(true)

	TextAreaContainerStyle = lipgloss.NewStyle().
		Padding(1, 2, 0, 2).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(t.ContainerBorder))

	PaletteContainerStyle = lipgloss.NewStyle().
		Padding(0, 2).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(t.ContainerBorder))

	PaletteHeaderStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.PaletteHeader)).
		Italic(true).
		MarginBottom(1)

	PaletteItemStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.PaletteItem))

	PaletteSelectedItemStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.PaletteSelected))
	if t.SelectedBg != "" {
		PaletteSelectedItemStyle = PaletteSelectedItemStyle.Background(lipgloss.Color(t.SelectedBg)).Bold(true)
	}

	PaletteGroupMemberStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.PaletteGroupMember))

	PaletteDescriptionStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.PaletteDescription))

	TabStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.Tab)).
		Padding(0, 1)

	ActiveTabStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.ActiveTab)).
		Bold(true).
		Padding(0, 1)

	SearchPlaceholderStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.SearchPlaceholder))

	PreviewBoxStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(t.ContainerBorder)).
		Padding(0, 1)

	PreviewTitleStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.PreviewTitle)).
		Bold(true)

	PreviewDescriptionStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.PreviewDescription))

	LightGreyDotStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(t.SpinnerDot1))
	GreyDotStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(t.SpinnerDot2))
	DarkGreyDotStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(t.SpinnerDot3))

	TypingSpinner = buildTypingSpinner()
}

func setDarkTheme(isDark bool) {
	if isDark {
		ApplyTheme(DarkTheme)
		return
	}
	ApplyTheme(LightTheme)
}

func toolCallArgStyle() lipgloss.Style {
	return ToolCallArgStyle
}

var (
	// Message Styles
	InitMessageStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("244")).
				Italic(true).
				Padding(0, 1).
				Bold(true)

	DirectoryWelcomeStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("39")).
				Italic(true).
				Padding(0, 1).
				Bold(true)

	UserInputStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("244")).
			Padding(0, 1)

	ImageMessageStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				Foreground(lipgloss.Color("244")).
				BorderForeground(lipgloss.Color("244")).
				Padding(0, 1)

	CommandInputStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color("99")).
				Padding(0, 1)

	CommandResultStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color("99")).
				Padding(0, 1).
				BorderTop(false).
				BorderBottom(false).
				BorderRight(false)

	CommandErrorStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color("9")).
				Foreground(lipgloss.Color("9")).
				Padding(0, 1)

	// Tool Messages Styles
	ToolCallStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("221")).
			Bold(true)

	ToolCallArgStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("15"))

	ToolSuccessStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("78"))

	ToolErrorStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("196")).
			Bold(true)

	ToolMutedStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("244"))

	ToolResultStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("244"))

	DiffAddStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("78"))

	DiffDeleteStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("196"))

	CompactedSummaryHeaderStyle = lipgloss.NewStyle().
					Foreground(lipgloss.Color("214")).
					Bold(true)

	// Status Bar Styles
	StatusStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("208"))
	ModelInfoStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("69"))
	TokenCountStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("78"))

	StatusBarMsgStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("51"))

	StatusBarTitleStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("228")).
				Bold(true)

	AskingStatusStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("228")).
				Italic(true)

	ThinkingStatusStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("213")).
				Italic(true)

	GeneratingStatusStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("51")).
				Italic(true)

	ThinkingTextStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("244")).
				Italic(true)

	// Input Styles
	TextAreaContainerStyle = lipgloss.NewStyle().
				Padding(1, 2, 0, 2).
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color("240"))

	// Palette & Modal Styles
	PaletteContainerStyle = lipgloss.NewStyle().
				Padding(0, 2).
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color("240"))

	PaletteHeaderStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("240")).
				Italic(true).
				MarginBottom(1)

	PaletteItemStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("244"))

	PaletteSelectedItemStyle = lipgloss.NewStyle().
					Foreground(lipgloss.Color("51"))

	PaletteGroupMemberStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("117"))

	PaletteDescriptionStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("240"))

	TabStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("240")).
			Padding(0, 1)

	ActiveTabStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("228")).
			Bold(true).
			Padding(0, 1)

	SearchPlaceholderStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("240"))

	PreviewBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("240")).
			Padding(0, 1)

	PreviewTitleStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("228")).
				Bold(true)

	PreviewDescriptionStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("246"))

	// Spinner Dot Styles
	LightGreyDotStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
	GreyDotStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	DarkGreyDotStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("238"))
)
