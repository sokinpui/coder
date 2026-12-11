package ui

import (
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/lipgloss/v2"
)

var TypingSpinner = buildTypingSpinner()

func buildTypingSpinner() spinner.Spinner {
	dot := "•"
	return spinner.Spinner{
		FPS: time.Second / 5,
		Frames: []string{
			lipgloss.JoinHorizontal(lipgloss.Bottom, LightGreyDotStyle.Render(dot), LightGreyDotStyle.Render(dot), LightGreyDotStyle.Render(dot)),
			lipgloss.JoinHorizontal(lipgloss.Bottom, LightGreyDotStyle.Render(dot), GreyDotStyle.Render(dot), LightGreyDotStyle.Render(dot)),
			lipgloss.JoinHorizontal(lipgloss.Bottom, LightGreyDotStyle.Render(dot), GreyDotStyle.Render(dot), DarkGreyDotStyle.Render(dot)),
			lipgloss.JoinHorizontal(lipgloss.Bottom, DarkGreyDotStyle.Render(dot), LightGreyDotStyle.Render(dot), GreyDotStyle.Render(dot)),
			lipgloss.JoinHorizontal(lipgloss.Bottom, GreyDotStyle.Render(dot), DarkGreyDotStyle.Render(dot), LightGreyDotStyle.Render(dot)),
			lipgloss.JoinHorizontal(lipgloss.Bottom, LightGreyDotStyle.Render(dot), GreyDotStyle.Render(dot), DarkGreyDotStyle.Render(dot)),
		},
	}
}

func RenderThinkingSpinner(text, spinnerView string) string {
	thinkingText := ThinkingTextStyle.Render(text)
	fullMessage := lipgloss.JoinHorizontal(lipgloss.Bottom, thinkingText, spinnerView)
	return lipgloss.NewStyle().Padding(0, 2).Render(fullMessage)
}
