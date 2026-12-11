package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func applyCanvasTheme(content string, width, height int, theme Theme) string {
	if content == "" || (theme.Background == "" && theme.Foreground == "") {
		return content
	}

	bgParam := hexToSGRParam(theme.Background, true)
	fgParam := hexToSGRParam(theme.Foreground, false)
	if bgParam == "" && fgParam == "" {
		return content
	}

	var baseParams []string
	if bgParam != "" {
		baseParams = append(baseParams, bgParam)
	}
	if fgParam != "" {
		baseParams = append(baseParams, fgParam)
	}
	baseSGR := "\x1b[" + strings.Join(baseParams, ";") + "m"

	bgSGR := ""
	if bgParam != "" {
		bgSGR = "\x1b[" + bgParam + "m"
	}
	fgSGR := ""
	if fgParam != "" {
		fgSGR = "\x1b[" + fgParam + "m"
	}

	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var sb strings.Builder
	sb.Grow(len(content) + len(lines)*(len(baseSGR)+16))

	for i, line := range lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(baseSGR)
		rewriteLineSGR(&sb, line, baseSGR, bgSGR, fgSGR, bgParam, fgParam)
		if width > 0 {
			if pad := width - ansi.StringWidth(line); pad > 0 {
				sb.WriteString(strings.Repeat(" ", pad))
			}
		}
		sb.WriteString("\x1b[0m")
	}

	if height > len(lines) && width > 0 {
		blankRow := baseSGR + strings.Repeat(" ", width) + "\x1b[0m"
		for i := len(lines); i < height; i++ {
			sb.WriteByte('\n')
			sb.WriteString(blankRow)
		}
	}

	return sb.String()
}

func hexToSGRParam(hexColor string, isBg bool) string {
	trimmed := strings.TrimPrefix(strings.TrimSpace(hexColor), "#")
	if len(trimmed) != 6 {
		return ""
	}
	r, errR := strconv.ParseUint(trimmed[0:2], 16, 8)
	g, errG := strconv.ParseUint(trimmed[2:4], 16, 8)
	b, errB := strconv.ParseUint(trimmed[4:6], 16, 8)
	if errR != nil || errG != nil || errB != nil {
		return ""
	}
	prefix := 38
	if isBg {
		prefix = 48
	}
	return fmt.Sprintf("%d;2;%d;%d;%d", prefix, r, g, b)
}

func rewriteLineSGR(sb *strings.Builder, line, baseSGR, bgSGR, fgSGR, bgParam, fgParam string) {
	i := 0
	n := len(line)
	for i < n {
		if line[i] != '\x1b' {
			nextEsc := strings.IndexByte(line[i:], '\x1b')
			if nextEsc == -1 {
				sb.WriteString(line[i:])
				return
			}
			sb.WriteString(line[i : i+nextEsc])
			i += nextEsc
			continue
		}

		if i+1 >= n {
			sb.WriteByte(line[i])
			return
		}

		switch line[i+1] {
		case '[':
			end := i + 2
			for end < n && !(line[end] >= 0x40 && line[end] <= 0x7E) {
				end++
			}
			if end >= n {
				sb.WriteString(line[i:])
				return
			}
			if line[end] != 'm' {
				sb.WriteString(line[i : end+1])
				i = end + 1
				continue
			}
			rewriteSGRSequence(sb, line[i+2:end], baseSGR, bgSGR, fgSGR, bgParam, fgParam)
			i = end + 1

		case ']':
			end := i + 2
			for end < n {
				if line[end] == 0x07 {
					end++
					break
				}
				if line[end] == '\x1b' && end+1 < n && line[end+1] == '\\' {
					end += 2
					break
				}
				end++
			}
			sb.WriteString(line[i:end])
			i = end

		case '_', 'P', 'X', '^':
			end := i + 2
			for end < n {
				if line[end] == '\x1b' && end+1 < n && line[end+1] == '\\' {
					end += 2
					break
				}
				end++
			}
			sb.WriteString(line[i:end])
			i = end

		default:
			sb.WriteString(line[i : i+2])
			i += 2
		}
	}
}

func rewriteSGRSequence(sb *strings.Builder, params, baseSGR, bgSGR, fgSGR, bgParam, fgParam string) {
	if params == "" || params == "0" {
		sb.WriteString("\x1b[0m")
		sb.WriteString(baseSGR)
		return
	}
	if params == "39" && fgSGR != "" {
		sb.WriteString(fgSGR)
		return
	}
	if params == "49" && bgSGR != "" {
		sb.WriteString(bgSGR)
		return
	}

	parts := strings.Split(params, ";")
	out := make([]string, 0, len(parts)+2)

	for k := 0; k < len(parts); k++ {
		p := parts[k]
		switch p {
		case "38", "48", "58":
			out = append(out, p)
			if k+1 < len(parts) && parts[k+1] == "5" && k+2 < len(parts) {
				out = append(out, parts[k+1], parts[k+2])
				k += 2
			} else if k+1 < len(parts) && parts[k+1] == "2" && k+4 < len(parts) {
				out = append(out, parts[k+1], parts[k+2], parts[k+3], parts[k+4])
				k += 4
			}
		case "", "0":
			out = append(out, p)
			if bgParam != "" {
				out = append(out, bgParam)
			}
			if fgParam != "" {
				out = append(out, fgParam)
			}
		case "39":
			if fgParam != "" {
				out = append(out, fgParam)
			} else {
				out = append(out, p)
			}
		case "49":
			if bgParam != "" {
				out = append(out, bgParam)
			} else {
				out = append(out, p)
			}
		default:
			out = append(out, p)
		}
	}

	sb.WriteString("\x1b[")
	sb.WriteString(strings.Join(out, ";"))
	sb.WriteByte('m')
}
