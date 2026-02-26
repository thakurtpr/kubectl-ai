// Package render handles terminal output with spinners and markdown rendering.
package render

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
)

var (
	errorStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Bold(true)
	warningStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	infoStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("12"))
	boldStyle    = lipgloss.NewStyle().Bold(true)
)

// Spinner prints a simple text spinner and returns a stop function.
// Call stop() to clear the spinner line when done.
func Spinner(msg string) func() {
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	done := make(chan struct{})

	go func() {
		i := 0
		for {
			select {
			case <-done:
				return
			default:
				fmt.Fprintf(os.Stderr, "\r%s %s", infoStyle.Render(frames[i%len(frames)]), msg)
				time.Sleep(80 * time.Millisecond)
				i++
			}
		}
	}()

	return func() {
		close(done)
		// Clear the spinner line
		fmt.Fprintf(os.Stderr, "\r%s\r", strings.Repeat(" ", len(msg)+4))
	}
}

// PrintError prints a formatted error message in red with a suggestion.
func PrintError(err error, suggestion string) {
	fmt.Fprintln(os.Stderr, errorStyle.Render("Error: ")+err.Error())
	if suggestion != "" {
		fmt.Fprintln(os.Stderr, warningStyle.Render("Suggestion: ")+suggestion)
	}
}

// PrintInfo prints an informational message.
func PrintInfo(msg string) {
	fmt.Fprintln(os.Stderr, infoStyle.Render("ℹ ")+msg)
}

// RenderMarkdown renders markdown text for the terminal using glamour.
// Falls back to plain text if glamour rendering fails.
func RenderMarkdown(text string) string {
	renderer, err := glamour.NewTermRenderer(
		glamour.WithAutoStyle(),
		glamour.WithWordWrap(120),
	)
	if err != nil {
		return text
	}

	rendered, err := renderer.Render(text)
	if err != nil {
		return text
	}
	return rendered
}

// PrintResponse prints the LLM response to stdout.
// If raw is false, the text is rendered with glamour markdown styling.
func PrintResponse(text string, raw bool) {
	if raw {
		fmt.Print(text)
		return
	}
	fmt.Print(RenderMarkdown(text))
}

// PrintHeader prints a styled section header.
func PrintHeader(text string) {
	fmt.Fprintln(os.Stderr, boldStyle.Render("━━━ "+text+" ━━━"))
}

// ClearScreen clears the terminal screen.
func ClearScreen() {
	fmt.Print("\033[H\033[2J")
}
