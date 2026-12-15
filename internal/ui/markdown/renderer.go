package markdown

import (
	_ "embed"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"charm.land/glamour/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

//go:embed my-dark.json
var myDarkTheme []byte

//go:embed my-dark-classic.json
var myDarkClassicTheme []byte

//go:embed my-light.json
var myLightTheme []byte

//go:embed my-alabaster.json
var myAlabasterTheme []byte

const (
	ThemeDark        = "dark"
	ThemeDarkClassic = "dark-classic"
	ThemeLight       = "light"
	ThemeAlabaster   = "alabaster"
)

type poolKey struct {
	width int
	theme string
}

const maxRendererPools = 4

var (
	poolMu      sync.RWMutex
	pools       = make(map[poolKey]*sync.Pool)
	poolOrder   []poolKey
	activeTheme atomic.Value
)

func init() {
	activeTheme.Store(ThemeDark)
	registerChromaThemes()
}

func registerChromaThemes() {
	styles.Register(chroma.MustNewStyle("coder-dark", chroma.StyleEntries{
		chroma.Text:                "#C4C4C4",
		chroma.Error:               "#F1F1F1 bg:#F05B5B",
		chroma.Comment:             "#676767",
		chroma.CommentPreproc:      "#FF875F",
		chroma.Keyword:             "#00AAFF",
		chroma.KeywordReserved:     "#FF5FD2",
		chroma.KeywordNamespace:    "#FF5F87",
		chroma.KeywordType:         "#6E6ED8",
		chroma.Operator:            "#EF8080",
		chroma.Punctuation:         "#E8E8A8",
		chroma.Name:                "#C4C4C4",
		chroma.NameBuiltin:         "#FF8EC7",
		chroma.NameTag:             "#B083EA",
		chroma.NameAttribute:       "#7A7AE6",
		chroma.NameClass:           "#F1F1F1 underline bold",
		chroma.NameDecorator:       "#FFFF87",
		chroma.NameFunction:        "#00D787",
		chroma.NameOther:           "#C4C4C4",
		chroma.LiteralNumber:       "#6EEFC0",
		chroma.LiteralString:       "#C69669",
		chroma.LiteralStringEscape: "#AFFFD7",
		chroma.GenericHeading:      "#E5E7EB bold bg:#3E4451",
		chroma.GenericDeleted:      "#FCA5A5 bg:#4B2529",
		chroma.GenericEmph:         "italic",
		chroma.GenericInserted:     "#6EE7B7 bg:#1E3A2F",
		chroma.GenericStrong:       "bold",
		chroma.GenericSubheading:   "#7AA2F7 bold bg:#2C364A",
		chroma.Background:          "#C4C4C4 bg:#373737",
	}))
	styles.Register(chroma.MustNewStyle("coder-light", chroma.StyleEntries{
		chroma.Text:                "#33322E",
		chroma.Error:               "#962A2A bg:#EED5D3",
		chroma.Comment:             "#6B6962 italic",
		chroma.CommentPreproc:      "#9A441A",
		chroma.Keyword:             "#1D4ED8 bold",
		chroma.KeywordReserved:     "#7E22CE bold",
		chroma.KeywordNamespace:    "#9D174D",
		chroma.KeywordType:         "#5B21B6",
		chroma.Operator:            "#991B1B",
		chroma.Punctuation:         "#4A4945",
		chroma.Name:                "#33322E",
		chroma.NameBuiltin:         "#1E40AF",
		chroma.NameTag:             "#5B21B6",
		chroma.NameAttribute:       "#4338CA",
		chroma.NameClass:           "#262522 underline bold",
		chroma.NameConstant:        "#5B21B6",
		chroma.NameDecorator:       "#8A5A2B",
		chroma.NameFunction:        "#1E5B3A",
		chroma.NameOther:           "#33322E",
		chroma.LiteralNumber:       "#0F627A",
		chroma.LiteralString:       "#7C3A14",
		chroma.LiteralStringEscape: "#0F766E bold",
		chroma.GenericHeading:      "#2A2926 bold bg:#D7D2C6",
		chroma.GenericDeleted:      "#962A2A bg:#EED5D3",
		chroma.GenericEmph:         "italic",
		chroma.GenericInserted:     "#1E5B3A bg:#D3E6D8",
		chroma.GenericStrong:       "bold",
		chroma.GenericSubheading:   "#2C4B78 bold bg:#D3DCE8",
		chroma.Background:          "#33322E bg:#E2DED3",
	}))
	styles.Register(chroma.MustNewStyle("coder-alabaster", chroma.StyleEntries{
		chroma.Text:                "#000000",
		chroma.Error:               "#AA3731 bg:#FBE9E7",
		chroma.Comment:             "#AA3731",
		chroma.CommentPreproc:      "#AA3731",
		chroma.Keyword:             "#000000",
		chroma.KeywordConstant:     "#7A3E9D",
		chroma.KeywordReserved:     "#000000",
		chroma.KeywordNamespace:    "#000000",
		chroma.KeywordType:         "#000000",
		chroma.Operator:            "#000000",
		chroma.Punctuation:         "#777777",
		chroma.Name:                "#000000",
		chroma.NameBuiltin:         "#000000",
		chroma.NameTag:             "#325CC0",
		chroma.NameAttribute:       "#000000",
		chroma.NameClass:           "#325CC0",
		chroma.NameConstant:        "#7A3E9D",
		chroma.NameDecorator:       "#7A3E9D",
		chroma.NameFunction:        "#325CC0",
		chroma.NameNamespace:       "#325CC0",
		chroma.NameOther:           "#000000",
		chroma.LiteralNumber:       "#7A3E9D",
		chroma.LiteralString:       "#448C27",
		chroma.LiteralStringEscape: "#777777",
		chroma.LiteralStringRegex:  "#448C27",
		chroma.LiteralStringSymbol: "#7A3E9D",
		chroma.GenericHeading:      "#325CC0 bold bg:#E5E5E5",
		chroma.GenericDeleted:      "#AA3731 bg:#FBE9E7",
		chroma.GenericEmph:         "italic",
		chroma.GenericInserted:     "#448C27 bg:#E9F5E6",
		chroma.GenericStrong:       "bold",
		chroma.GenericSubheading:   "#325CC0 bold bg:#EAEAEA",
		chroma.Background:          "#000000 bg:#F0F0F0",
	}))
}

func normalizeTheme(theme string) string {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case ThemeDarkClassic:
		return ThemeDarkClassic
	case ThemeLight:
		return ThemeLight
	case ThemeAlabaster:
		return ThemeAlabaster
	default:
		return ThemeDark
	}
}

func ActiveTheme() string {
	if v, ok := activeTheme.Load().(string); ok && v != "" {
		return v
	}
	return ThemeDark
}

func SetTheme(theme string) bool {
	next := normalizeTheme(theme)
	prev := activeTheme.Swap(next)
	return prev != next
}

func IsDarkBackground() bool {
	t := ActiveTheme()
	return t != ThemeLight && t != ThemeAlabaster
}

func SetDarkBackground(isDark bool) bool {
	if isDark {
		return SetTheme(ThemeDark)
	}
	return SetTheme(ThemeLight)
}

func getRendererPool(width int) *sync.Pool {
	if width <= 0 {
		width = 80
	}

	themeName := ActiveTheme()
	key := poolKey{width: width, theme: themeName}

	poolMu.RLock()
	p, ok := pools[key]
	poolMu.RUnlock()
	if ok {
		return p
	}

	poolMu.Lock()
	defer poolMu.Unlock()
	if p, ok := pools[key]; ok {
		return p
	}

	var opts []glamour.TermRendererOption
	switch themeName {
	case ThemeDarkClassic:
		opts = []glamour.TermRendererOption{
			glamour.WithStylesFromJSONBytes(myDarkClassicTheme),
			glamour.WithWordWrap(width),
		}
	case ThemeLight:
		opts = []glamour.TermRendererOption{
			glamour.WithStylesFromJSONBytes(myLightTheme),
			glamour.WithChromaFormatter("terminal16m"),
			glamour.WithWordWrap(max(20, width-2)),
		}
	case ThemeAlabaster:
		opts = []glamour.TermRendererOption{
			glamour.WithStylesFromJSONBytes(myAlabasterTheme),
			glamour.WithChromaFormatter("terminal16m"),
			glamour.WithWordWrap(max(20, width-2)),
		}
	default:
		opts = []glamour.TermRendererOption{
			glamour.WithStylesFromJSONBytes(myDarkTheme),
			glamour.WithChromaFormatter("terminal16m"),
			glamour.WithWordWrap(max(20, width-2)),
		}
	}

	p = &sync.Pool{
		New: func() any {
			tr, err := glamour.NewTermRenderer(opts...)
			if err != nil {
				return nil
			}
			return tr
		},
	}
	if len(poolOrder) >= maxRendererPools {
		evictKey := poolOrder[0]
		poolOrder = poolOrder[1:]
		delete(pools, evictKey)
	}
	pools[key] = p
	poolOrder = append(poolOrder, key)
	return p
}

type Renderer struct {
	width int
}

func NewRenderer(width int) (*Renderer, error) {
	if width <= 0 {
		width = 80
	}
	p := getRendererPool(width)
	tr := p.Get()
	if tr == nil {
		return nil, fmt.Errorf("failed to create glamour renderer")
	}
	p.Put(tr)
	return &Renderer{width: width}, nil
}

func (r *Renderer) Render(content string) (string, error) {
	if content == "" {
		return "", nil
	}
	width := 80
	if r != nil && r.width > 0 {
		width = r.width
	}
	p := getRendererPool(width)
	v := p.Get()
	if v == nil {
		return content, fmt.Errorf("failed to acquire renderer from pool")
	}
	tr := v.(*glamour.TermRenderer)
	defer p.Put(tr)
	rendered, err := tr.Render(content)
	if err != nil {
		return rendered, err
	}
	return ExpandTabs(rendered, 4), nil
}

func (r *Renderer) RenderLines(content string) ([]string, error) {
	rendered, err := r.Render(content)
	if err != nil {
		return nil, err
	}
	return strings.Split(rendered, "\n"), nil
}

func (r *Renderer) Width() int {
	if r == nil {
		return 0
	}
	return r.width
}

func Render(content string, width int) string {
	if strings.TrimSpace(content) == "" {
		return content
	}
	r, err := NewRenderer(width)
	if err != nil {
		return content
	}
	rendered, err := r.Render(content)
	if err != nil {
		return content
	}
	return strings.TrimRight(rendered, "\n")
}

func RenderLines(content string, width int) ([]string, error) {
	r, err := NewRenderer(width)
	if err != nil {
		return strings.Split(content, "\n"), err
	}
	return r.RenderLines(content)
}

func ExpandTabs(s string, tabWidth int) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	if tabWidth <= 0 {
		tabWidth = 4
	}

	var sb strings.Builder
	sb.Grow(len(s) + 16)

	col := 0
	i := 0
	n := len(s)

	for i < n {
		b := s[i]

		if b == '\n' || b == '\r' {
			sb.WriteByte(b)
			col = 0
			i++
			continue
		}

		if b == '\x1b' {
			seqLen := ansiSequenceLength(s[i:])
			sb.WriteString(s[i : i+seqLen])
			i += seqLen
			continue
		}

		if b == '\t' {
			spaces := tabWidth - (col % tabWidth)
			for range spaces {
				sb.WriteByte(' ')
			}
			col += spaces
			i++
			continue
		}

		if b < 128 {
			sb.WriteByte(b)
			if b >= 32 {
				col++
			}
			i++
			continue
		}

		r, size := utf8.DecodeRuneInString(s[i:])
		sb.WriteString(s[i : i+size])
		col += ansi.StringWidth(string(r))
		i += size
	}

	return sb.String()
}

func ansiSequenceLength(s string) int {
	if len(s) < 2 {
		return len(s)
	}

	switch s[1] {
	case '[':
		for i := 2; i < len(s); i++ {
			if s[i] >= 0x40 && s[i] <= 0x7E {
				return i + 1
			}
		}
		return len(s)
	case ']':
		for i := 2; i < len(s); i++ {
			if s[i] == 0x07 {
				return i + 1
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
		}
		return len(s)
	default:
		return 2
	}
}

func RenderStreamMarkdown(content string, width int) ([]string, error) {
	if content == "" {
		return nil, nil
	}
	r, err := NewRenderer(width)
	if err != nil {
		return strings.Split(content, "\n"), err
	}
	return r.RenderLines(content)
}
