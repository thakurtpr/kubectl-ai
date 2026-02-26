package context

import (
	"fmt"
	"strings"

	"github.com/thakurpr/kube-ai/internal/collector"
)

const (
	// MaxContextChars is the hard cap on assembled context length (~80k characters).
	MaxContextChars = 80_000
)

// Truncate applies token-aware truncation to a ResourceSnapshot so the assembled
// context stays within MaxContextChars. Priority (highest → lowest):
//  1. Metadata — never truncated
//  2. Warning events — never truncated
//  3. Normal events — may be dropped
//  4. Logs — truncated from oldest end
//  5. RawDescribe — truncated last
func Truncate(snap *collector.ResourceSnapshot) *collector.ResourceSnapshot {
	// Work on a shallow copy so the caller's snapshot is unchanged.
	s := *snap
	s.Metadata = copyMap(snap.Metadata)
	s.Logs = copyMap(snap.Logs)
	s.Events = append([]collector.EventEntry(nil), snap.Events...)
	s.Related = append([]collector.RelatedResource(nil), snap.Related...)

	// Iteratively build and check length.
	for {
		ctx := Build(&s)
		if len(ctx) <= MaxContextChars {
			return &s
		}

		// Try to trim Normal events first.
		if trimmedNormals := trimNormalEvents(&s); trimmedNormals {
			continue
		}

		// Trim logs (oldest lines from each container).
		if trimmedLogs := trimLogs(&s); trimmedLogs {
			continue
		}

		// Trim RawDescribe.
		if s.RawDescribe != "" {
			s.RawDescribe = truncateString(s.RawDescribe, len(s.RawDescribe)/2, "[... truncated ...]")
			continue
		}

		// Nothing more to trim — break to avoid infinite loop.
		break
	}

	return &s
}

func trimNormalEvents(s *collector.ResourceSnapshot) bool {
	for i := len(s.Events) - 1; i >= 0; i-- {
		if s.Events[i].Type == "Normal" {
			s.Events = append(s.Events[:i], s.Events[i+1:]...)
			return true
		}
	}
	return false
}

func trimLogs(s *collector.ResourceSnapshot) bool {
	for container, logs := range s.Logs {
		if logs == "" {
			continue
		}
		lines := strings.Split(logs, "\n")
		if len(lines) <= 10 {
			continue
		}
		// Drop the oldest half of lines.
		kept := lines[len(lines)/2:]
		truncated := fmt.Sprintf("[... %d lines truncated ...]\n", len(lines)/2)
		s.Logs[container] = truncated + strings.Join(kept, "\n")
		return true
	}
	return false
}

func truncateString(s string, maxLen int, suffix string) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "\n" + suffix
}

func copyMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
