package timer

import (
	"log/slog"
	"strings"
	"time"
)

func Start(log *slog.Logger, msg string) *Timer {
	now := time.Now()
	log.Debug(msg)
	return &Timer{log, msg, now}
}

type Timer struct {
	log *slog.Logger
	msg string
	now time.Time
}

func (t *Timer) Stop(err *error) {
	if *err != nil {
		return
	}
	t.log.Info(toPast(t.msg), slog.Duration("in", time.Since(t.now)))
}

var irregulars = map[string]string{
	"beginning":     "began",
	"running":       "ran",
	"swimming":      "swam",
	"coming":        "came",
	"going":         "went",
	"being":         "was",
	"seeing":        "saw",
	"doing":         "did",
	"getting":       "got",
	"making":        "made",
	"taking":        "took",
	"writing":       "wrote",
	"driving":       "drove",
	"eating":        "ate",
	"drinking":      "drank",
	"flying":        "flew",
	"choosing":      "chose",
	"speaking":      "spoke",
	"thinking":      "thought",
	"buying":        "bought",
	"bringing":      "brought",
	"catching":      "caught",
	"teaching":      "taught",
	"standing":      "stood",
	"understanding": "understood",
}

// toPast converts an -ing phrase to past tense
func toPast(msg string) string {
	words := strings.SplitN(msg, " ", 2)
	if len(words) == 0 {
		return msg
	}
	verb := words[0]

	// Handle irregulars
	if past, ok := irregulars[verb]; ok {
		if len(words) > 1 {
			return past + " " + words[1]
		}
		return past
	}

	// Regular verbs: strip "ing" and add "ed"
	base := strings.TrimSuffix(verb, "ing")
	// crude handling for doubling/ending cases
	if strings.HasSuffix(base, "y") {
		base = base[:len(base)-1] + "ied"
	} else if strings.HasSuffix(base, "e") {
		base = base + "d"
	} else {
		base = base + "ed"
	}

	if len(words) > 1 {
		return base + " " + words[1]
	}
	return base
}
